package websrv

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jenmud/gorun"
)

// tryRequest posts v to path as alice, a user an auth proxy signed in, or as no one.
func tryRequest(t *testing.T, a *app, path string, body []byte, contentType string, signedIn bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	if signedIn {
		req.Header.Set("X-Forwarded-User", "alice")
	}
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	return rec
}

// A chat's tasks have their checks tried on the server asked for; one that can't run is sent
// back to the model, and the fixed tasks offered with how their checks went, and kept.
func TestChatTriesChecks(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	a.auth = newAuth(context.Background(), "", "", "alice", a.store)
	if err := a.store.SetSetting(context.Background(), captureSetting, "on"); err != nil {
		t.Fatal(err)
	}
	broken := "```toml\n[tasks.web]\nlocal = true\ncheck = \"no-such-command-gorun-test\"\ncmd = \"true\"\nverify = \"true\"\n```"
	fixed := "```toml\n[tasks.web]\nlocal = true\ncheck = \"test -e /no/such/file\"\ncmd = \"true\"\nverify = \"true\"\n```"
	e := &sequenceEngine{replies: []string{broken, fixed}}
	a.genp.Store(&generator{assistant: gorun.Assistant{Engine: e}})

	ask := func(signedIn bool) chatReply {
		data, _ := json.Marshal(chatRequest{Messages: []gorun.ChatMessage{{Role: "user", Content: "a web task"}}, Try: "local-1"})
		rec := tryRequest(t, a, "/assistant/chat", data, "application/json", signedIn)
		var out chatReply
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
		return out
	}
	out := ask(true)
	if out.TaskNames != "web" || out.TriedBad || !strings.Contains(out.Tried, "1 would run") {
		t.Fatalf("reply = %+v, want the fixed task offered, its check tried", out)
	}
	if last := e.asked[1][len(e.asked[1])-1].Content; !strings.Contains(last, "don't work") || !strings.Contains(last, "exit 127") {
		t.Errorf("the model was asked %q", last)
	}
	caps, _ := a.store.Captures(context.Background(), 0)
	if len(caps) != 1 || !strings.Contains(caps[0].Trial, `"would run"`) {
		t.Errorf("captures = %+v", caps)
	}

	// one that stays broken is still offered, marked
	e = &sequenceEngine{replies: []string{broken}}
	a.genp.Store(&generator{assistant: gorun.Assistant{Engine: e}})
	out = ask(true)
	if out.TaskNames != "web" || !out.TriedBad || out.TaskError != "" {
		t.Errorf("reply = %+v, want the broken task offered and marked", out)
	}

	// trying runs commands on a server, so it needs a signed-in user
	e = &sequenceEngine{replies: []string{broken}}
	a.genp.Store(&generator{assistant: gorun.Assistant{Engine: e}})
	out = ask(false)
	if len(e.asked) != 1 || out.TriedBad || !strings.Contains(out.Tried, "Sign in") {
		t.Errorf("reply = %+v after %d asks, want it untried", out, len(e.asked))
	}
}

// The Config page's generated tasks are tried too, and queued even when a check stays broken.
func TestGenerateTriesChecks(t *testing.T) {
	a, path := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	a.auth = newAuth(context.Background(), "", "", "alice", a.store)
	withModel(a, "[tasks.web]\nlocal = true\ncheck = \"no-such-command-gorun-test\"\ncmd = \"true\"\nverify = \"true\"\n")
	if page := get(t, a, "/config").Body.String(); !strings.Contains(page, `name="try" id="try" class=`) || !strings.Contains(page, "Sign in to try their checks") {
		t.Error("the try select isn't there, disabled, for someone not signed in")
	}
	form := url.Values{"request": {"a web task"}, "file": {path}, "try": {"local-1"}}
	rec := tryRequest(t, a, "/config/generate", []byte(form.Encode()), "application/x-www-form-urlencoded", true)
	msg, bad := flashOf(t, rec.Header().Get("Location"))
	if !bad || !strings.Contains(msg, "1 broken") || len(a.pending) != 1 {
		t.Errorf("flash %q (bad %v), pending %d", msg, bad, len(a.pending))
	}
}

package websrv

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/store"
)

// newHookApp is newTestApp with the login on, and a token for it; it returns the app, its
// guarded handler and the token.
func newHookApp(t *testing.T, tok store.HookToken) (*app, http.Handler, string) {
	t.Helper()
	a, path := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	src := "[tasks.hello]\ncmd = \"echo hi\"\nlocal = true\n\n[servers.hosts.local-1]\ntasks = [\"hello\"]\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.loadConfig(path); err != nil {
		t.Fatal(err)
	}
	addUser(t, a.store, "alice", "alice-pass", true)
	a.auth = newAuth(context.Background(), "", "", "", a.store)
	token, hash, prefix := newHookToken()
	tok.Hash, tok.Prefix, tok.CreatedAt = hash, prefix, time.Now()
	if _, err := a.store.AddHookToken(context.Background(), tok); err != nil {
		t.Fatal(err)
	}
	return a, a.guard(a.routes()), token
}

func callHook(h http.Handler, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// A token starts a run without anyone signed in, the run is recorded as started by the
// webhook, and the call is kept.
func TestHookTokenStartsARun(t *testing.T) {
	a, h, token := newHookApp(t, store.HookToken{Name: "deploy", Target: "task:hello"})
	ctx := context.Background()

	rec := callHook(h, "/hooks/"+token, `{"ref": "refs/heads/main", "repository": {"name": "x"}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var resp struct {
		RunID   string   `json:"run_id"`
		URL     string   `json:"url"`
		Servers []string `json:"servers"`
		Tasks   []string `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resp.RunID, "hook-") || !strings.HasSuffix(resp.URL, "/history/"+resp.RunID) ||
		!slices.Equal(resp.Servers, []string{"local-1"}) || !slices.Equal(resp.Tasks, []string{"hello"}) {
		t.Errorf("answer = %+v", resp)
	}

	var run *store.RunDetail
	waitFor(t, func() bool {
		d, err := a.store.GetRun(ctx, resp.RunID)
		run = d
		return err == nil && d != nil && d.Finished
	})
	if !run.Success || run.Origin == nil || run.Origin.Trigger != "webhook" || run.Origin.Labels["webhook"] != "deploy" {
		t.Errorf("run = %+v, origin %+v", run.RunSummary, run.Origin)
	}
	calls, err := a.store.HookCalls(ctx, 10)
	if err != nil || len(calls) != 1 || calls[0].RunID != resp.RunID || calls[0].Status != http.StatusAccepted || calls[0].TokenName != "deploy" {
		t.Errorf("calls = %+v, %v", calls, err)
	}
	toks, _ := a.store.HookTokens(ctx)
	if len(toks) != 1 || toks[0].LastUsedAt.IsZero() {
		t.Errorf("the token's last use wasn't noted: %+v", toks)
	}
}

// A token may only run what it was made for, and every refusal is kept with the call.
func TestHookTokenScope(t *testing.T) {
	a, h, token := newHookApp(t, store.HookToken{Name: "web-only", Servers: []string{"local-1"}, Target: "task:hello"})
	for _, c := range []struct {
		path, body string
		want       int
	}{
		{"/hooks/" + token + "?server=db-1", "", http.StatusForbidden},                    // a server it may not use
		{"/hooks/" + token + "?bundle=all", "", http.StatusForbidden},                     // another target
		{"/hooks/" + token, `{"tasks": ["hello"], "bundle": "x"}`, http.StatusBadRequest}, // two targets
		{"/hooks/" + token + "?gorunfile=other", "", http.StatusBadRequest},               // one Gorunfile only
		{"/hooks/" + token + "?check=1&force=1", "", http.StatusBadRequest},               // both
		{"/hooks/gorun_not-a-token", "", http.StatusNotFound},
	} {
		if rec := callHook(h, c.path, c.body); rec.Code != c.want {
			t.Errorf("POST %s %s: status %d, want %d: %s", c.path, c.body, rec.Code, c.want, rec.Body)
		}
	}
	calls, _ := a.store.HookCalls(context.Background(), 10)
	if len(calls) != 5 {
		t.Errorf("kept %d calls, want the 5 with a known token", len(calls))
	}
	for _, c := range calls {
		if c.RunID != "" || c.Message == "" {
			t.Errorf("refused call = %+v", c)
		}
	}
}

func TestHookServersDefaultToTheTokensOwn(t *testing.T) {
	cfg := &gorun.Config{Servers: []gorun.Server{{Name: "web-1"}, {Name: "web-2"}, {Name: "db-1"}}}
	if got, err := hookServers(cfg, nil, nil); err != nil || !slices.Equal(got, []string{"web-1", "web-2", "db-1"}) {
		t.Errorf("no limit: %v, %v", got, err)
	}
	if got, err := hookServers(cfg, []string{"web-2", "web-1", "gone"}, nil); err != nil || !slices.Equal(got, []string{"web-1", "web-2"}) {
		t.Errorf("the token's: %v, %v", got, err)
	}
	if _, err := hookServers(cfg, []string{"web-1"}, []string{"db-1"}); err == nil {
		t.Error("asked for a server the token doesn't allow")
	}
	if _, err := hookServers(cfg, nil, []string{"nope"}); err == nil {
		t.Error("asked for a server that isn't there")
	}
}

// Making a token needs a signed-in user, even with no login; the page shows it once and only
// its hash is kept.
func TestAddingATokenShowsItOnceAndKeepsItsHash(t *testing.T) {
	a, h, _ := newHookApp(t, store.HookToken{Name: "first"})
	form := url.Values{"name": {"ci"}, "servers": {"local-1"}, "target_kind": {"bundle"}, "target": {"@all"}}
	req := func(cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/webhooks/tokens/add", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	if rec := req(nil); rec.Code != http.StatusForbidden {
		t.Errorf("not signed in: status %d", rec.Code)
	}
	rec := req(signInCookie(t, a, "alice", "alice-pass"))
	body := rec.Body.String()
	i := strings.Index(body, "data-new-token>")
	if rec.Code != http.StatusOK || i < 0 {
		t.Fatalf("status %d, no token shown", rec.Code)
	}
	token, _, _ := strings.Cut(body[i+len("data-new-token>"):], "<")
	tok, found, err := a.store.HookTokenByHash(context.Background(), hashHookToken(token))
	if err != nil || !found || tok.Target != "bundle:all" || !slices.Equal(tok.Servers, []string{"local-1"}) || tok.CreatedBy != "alice" {
		t.Errorf("kept %+v, %v, %v", tok, found, err)
	}
	if strings.Contains(tok.Hash, token) || tok.Hash == token {
		t.Error("the token itself was kept")
	}
	if page := get(t, a, "/webhooks").Body.String(); strings.Contains(page, token) || !strings.Contains(page, "ci") {
		t.Error("the page shows the token again, or doesn't list it")
	}
}

// received is the requests a test webhook URL got.
type received struct {
	mu    sync.Mutex
	reqs  []*http.Request
	body  [][]byte
	codes []int // answers to give, in turn; then 200
}

func (rc *received) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	rc.mu.Lock()
	rc.reqs, rc.body = append(rc.reqs, r), append(rc.body, b)
	code := http.StatusOK
	if len(rc.codes) > 0 {
		code, rc.codes = rc.codes[0], rc.codes[1:]
	}
	rc.mu.Unlock()
	w.WriteHeader(code)
}

func eventJSON(t *testing.T, ev any) []byte {
	t.Helper()
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A failed run is posted once, signed, with its summary, failures and a link; a webhook that
// asked only for changes hears nothing.
func TestWebhooksPostAFailedRun(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	t.Setenv("GORUN_PUBLIC_URL", "https://gorun.example.com/")
	rc := &received{}
	srv := httptest.NewServer(rc)
	defer srv.Close()
	ctx := context.Background()
	add := func(name, format string, events ...string) {
		if _, err := a.store.AddWebhook(ctx, store.Webhook{Name: name, URL: srv.URL + "/" + name, Format: format, Events: events, Secret: "s3cret"}); err != nil {
			t.Fatal(err)
		}
	}
	add("ops", "json", notifyFailed, notifyStarted)
	add("changes", "slack", notifyChanged)

	a.applyEvent(eventJSON(t, store.Event{Type: "process_started", GorunUUID: "run-1", Title: "Deploy", Servers: []string{"web-1", "web-2"},
		Origin: &store.Origin{Trigger: "webhook", User: "gorun", Hostname: "ci"}}))
	a.applyEvent(eventJSON(t, store.Event{Type: "task", GorunUUID: "run-1", Server: "web-2", Task: "nginx", State: int(gorun.TaskFailed), Stderr: "nginx: bad config\nmore"}))
	a.applyEvent(eventJSON(t, store.Event{Type: "process_finished", GorunUUID: "run-1", Success: false, TotalTasks: 4, Failed: 1, Unchanged: 3, Duration: int64(3 * time.Second)}))
	a.notifier.wg.Wait()

	rc.mu.Lock()
	defer rc.mu.Unlock()
	if len(rc.reqs) != 2 {
		t.Fatalf("got %d posts, want started and failed to ops only", len(rc.reqs))
	}
	var events []string
	for i, r := range rc.reqs {
		if r.URL.Path != "/ops" {
			t.Errorf("posted to %s", r.URL.Path)
		}
		if got, want := r.Header.Get("X-Gorun-Signature-256"), signBody("s3cret", rc.body[i]); got != want {
			t.Errorf("signature %q, want %q", got, want)
		}
		var p hookPayload
		if err := json.Unmarshal(rc.body[i], &p); err != nil {
			t.Fatal(err)
		}
		events = append(events, p.Event)
		if p.Event != notifyFailed {
			continue
		}
		if p.Run.URL != "https://gorun.example.com/history/run-1" || p.Run.Title != "Deploy" || p.Run.Failed != 1 || p.Run.Success ||
			len(p.Run.Failures) != 1 || p.Run.Failures[0].Error != "nginx: bad config" || !strings.Contains(p.Text, "FAILED") {
			t.Errorf("failed payload = %+v", p)
		}
	}
	if !slices.Equal(events, []string{notifyStarted, notifyFailed}) {
		t.Errorf("events = %v", events)
	}
	hooks, _ := a.store.Webhooks(ctx)
	for _, h := range hooks {
		if h.Name == "ops" && (h.LastStatus != 200 || h.LastAt.IsZero()) {
			t.Errorf("ops last delivery = %d at %v", h.LastStatus, h.LastAt)
		}
	}
}

// A delivery that gets a 5xx is tried again; a 4xx isn't.
func TestWebhookDeliveryRetries(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	old := notifyBackoff
	notifyBackoff = time.Millisecond
	t.Cleanup(func() { notifyBackoff = old })
	rc := &received{codes: []int{502, 503}}
	srv := httptest.NewServer(rc)
	defer srv.Close()
	h := store.Webhook{Name: "x", URL: srv.URL, Format: "discord"}
	if status, err := a.deliver(context.Background(), h, notifyFinished, hookRun{ID: "r", Title: "t", Success: true}, notifyAttempts); err != nil || status != 200 || len(rc.reqs) != 3 {
		t.Errorf("status %d, err %v after %d tries", status, err, len(rc.reqs))
	}
	if rc.reqs[0].Header.Get("X-Gorun-Signature-256") != "" {
		t.Error("signed without a secret")
	}
	rc.codes = []int{404}
	if _, err := a.deliver(context.Background(), h, notifyFinished, hookRun{ID: "r"}, notifyAttempts); err == nil || len(rc.reqs) != 4 {
		t.Errorf("a 404 was tried %d times, err %v", len(rc.reqs)-3, err)
	}
}

func TestFinishedEventsPickTheMostSpecific(t *testing.T) {
	for _, c := range []struct {
		run   hookRun
		event string
	}{
		{hookRun{Success: true}, notifyFinished},
		{hookRun{Success: true, Changed: 2}, notifyChanged},
		{hookRun{Success: false, Changed: 2}, notifyFailed},
	} {
		event, matches := finishedEvents(c.run)
		if event != c.event || !slices.Contains(matches, notifyFinished) || !slices.Contains(matches, event) {
			t.Errorf("%+v: %s %v, want %s", c.run, event, matches, c.event)
		}
	}
}

func TestHookBodyFormats(t *testing.T) {
	run := hookRun{ID: "r", Title: "Deploy", URL: "https://g/history/r", Servers: []string{"a"}, Finished: true, Success: true, Total: 1, Changed: 1}
	for format, key := range map[string]string{"slack": `"text":`, "discord": `"embeds":`, "teams": `"AdaptiveCard"`, "json": `"run":`} {
		b, err := hookBody(format, notifyChanged, run)
		if err != nil || !strings.Contains(string(b), key) || !strings.Contains(string(b), "https://g/history/r") {
			t.Errorf("%s: %s, %v", format, b, err)
		}
	}
}

// A Teams workflow posts each attachment's content as a card, and refuses one it can't read.
func TestTeamsCard(t *testing.T) {
	type message struct {
		Type        string
		Attachments []struct {
			ContentType string
			Content     struct {
				Type, Version string
				Body          []struct {
					Type    string
					Inlines []struct{ Type, Text, Color string }
				}
				Actions []struct{ Type, Title, URL string }
			}
		}
	}
	card := func(event string, run hookRun) message {
		t.Helper()
		b, err := hookBody("teams", event, run)
		if err != nil {
			t.Fatal(err)
		}
		var m message
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if m.Type != "message" || len(m.Attachments) != 1 || m.Attachments[0].ContentType != "application/vnd.microsoft.card.adaptive" {
			t.Fatalf("not a Teams message: %s", b)
		}
		return m
	}
	run := hookRun{Title: "deploy_web_app", URL: "https://g/history/r", Servers: []string{"web-1"}, Finished: true, Total: 1, Failed: 1,
		Failures: []hookFailure{{Server: "web-1", Task: "copy_site_files"}}}
	c := card(notifyFailed, run).Attachments[0].Content
	if len(c.Body) != 2 || c.Body[0].Type != "RichTextBlock" || c.Body[0].Inlines[0].Text != run.Title || c.Body[0].Inlines[0].Color != "Attention" {
		t.Errorf("title: %+v", c.Body)
	} else if got := c.Body[1].Inlines[0].Text; got != summaryText(notifyFailed, run) || !strings.Contains(got, "copy_site_files") {
		t.Errorf("text: %q", got)
	}
	if len(c.Actions) != 1 || c.Actions[0].Type != "Action.OpenUrl" || c.Actions[0].URL != run.URL {
		t.Errorf("actions: %+v", c.Actions)
	}
	run.URL = ""
	if c := card(notifyFailed, run).Attachments[0].Content; len(c.Actions) != 0 {
		t.Errorf("a button with nowhere to go: %+v", c.Actions)
	}
}

func TestAddingATeamsWebhook(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	add := func(to string) string {
		rec := post(t, a, "/webhooks/add", url.Values{"name": {"ops"}, "url": {to}, "format": {"teams"}, "event": {notifyFailed}})
		loc, _ := url.QueryUnescape(rec.Header().Get("Location"))
		return loc
	}
	if got := add("https://contoso.webhook.office.com/webhookb2/x"); !strings.Contains(got, "May 2026") {
		t.Errorf("a retired address: %q", got)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }))
	t.Cleanup(srv.Close)
	add(srv.URL)
	hooks, err := a.store.Webhooks(context.Background())
	if err != nil || len(hooks) != 1 || hooks[0].Format != "teams" {
		t.Fatalf("webhooks: %+v, %v", hooks, err)
	}
	rec := post(t, a, "/webhooks/test", url.Values{"id": {hooks[0].ID}})
	if loc, _ := url.QueryUnescape(rec.Header().Get("Location")); !strings.Contains(loc, "check that the message arrives") {
		t.Errorf("a test Teams took: %q", loc)
	}
}

// A Slack or Discord URL is a secret, so a failed delivery never quotes it, and one gorun can't
// read says why instead of posting nowhere.
func TestWebhookURLStaysSecret(t *testing.T) {
	t.Setenv("GORUN_SECRET_KEY_FILE", "")
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	ctx := context.Background()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // nothing answers there
	id, err := a.store.AddWebhook(ctx, store.Webhook{Name: "ops", URL: srv.URL + "/services/url-token", Format: "slack", Events: []string{notifyFailed}})
	if err != nil {
		t.Fatal(err)
	}
	test := func() string {
		rec := post(t, a, "/webhooks/test", url.Values{"id": {id}})
		loc, _ := url.QueryUnescape(rec.Header().Get("Location"))
		return loc + get(t, a, "/webhooks").Body.String()
	}
	if got := test(); strings.Contains(got, "url-token") || !strings.Contains(got, "refused") {
		t.Errorf("a failed test shows the URL, or not why: %s", got)
	}
	if err := os.Remove(a.store.SecretKeyPath()); err != nil {
		t.Fatal(err)
	}
	if got := test(); !strings.Contains(got, "is missing") {
		t.Errorf("without the key: %s", got)
	}
	if got := get(t, a, "/secrets").Body.String(); !strings.Contains(got, "webhook ops") || !strings.Contains(got, "gorun secret reset") {
		t.Error("the Secrets page doesn't say the webhook can't be read")
	}
}

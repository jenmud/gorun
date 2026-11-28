package websrv

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jenmud/gorun/cmd/web/static"
)

// A Gorunfile edited as text is written when it loads, and left as it was, with the text kept on
// the page, when it doesn't.
func TestEditGorunfileAsText(t *testing.T) {
	a, path := newTestApp(t)
	t.Cleanup(a.stopScheduler)

	page := get(t, a, "/config/source").Body.String()
	if !strings.Contains(page, `data-gorunfile`) || !strings.Contains(page, "echo hi") {
		t.Fatalf("the page doesn't show the Gorunfile in the editor:\n%s", page)
	}

	good := "# kept\n[tasks.hello]\r\ncmd = \"echo {{ .vars.who }}\"\n[tasks.hello.vars]\nwho = \"there\"\n\n[servers.hosts.local-1]\ntasks = [\"hello\"]"
	if rec := post(t, a, "/config/source", url.Values{"file": {path}, "text": {good}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("save = %d: %s", rec.Code, rec.Body)
	}
	data, _ := os.ReadFile(path)
	if string(data) != strings.ReplaceAll(good, "\r\n", "\n")+"\n" {
		t.Errorf("file = %q", data)
	}
	a.mu.Lock()
	vars := a.cfg.Tasks["hello"].Vars
	a.mu.Unlock()
	if vars["who"] != "there" {
		t.Errorf("not reloaded: vars = %v", vars)
	}

	bad := "[tasks.hello]\ncmd = \"echo\"\nretries = \"many\"\n"
	rec := post(t, a, "/config/source", url.Values{"file": {path}, "text": {bad}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "many") || !strings.Contains(rec.Body.String(), "Not saved") {
		t.Fatalf("bad save = %d: %s", rec.Code, rec.Body)
	}
	if after, _ := os.ReadFile(path); string(after) != string(data) {
		t.Errorf("a Gorunfile that doesn't load was left written: %q", after)
	}

	// someone else's file, or one with unsaved changes on the Config page, isn't saved
	if rec := post(t, a, "/config/source", url.Values{"file": {"/etc/passwd"}, "text": {"x"}}); rec.Code != http.StatusSeeOther {
		t.Errorf("another file = %d", rec.Code)
	}
	form(t, a, "/config/add", url.Values{"kind": {"task"}, "name": {"other"}, "cmd": {"true"}, "file": {path}})
	if rec := post(t, a, "/config/source", url.Values{"file": {path}, "text": {good}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("saved over unsaved changes: %d", rec.Code)
	}
}

// A stored Gorunfile edited as text becomes a new version.
func TestEditStoredGorunfileAsText(t *testing.T) {
	a, st := newStoredApp(t)
	a.mu.Lock()
	path := a.cfgPath
	a.mu.Unlock()
	text := "title = \"default\"\n[tasks.web]\ncmd = \"echo web\"\n"
	if rec := post(t, a, "/config/source", url.Values{"file": {path}, "text": {text}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("save = %d: %s", rec.Code, rec.Body)
	}
	if got, _ := a.storedText("default"); got != text {
		t.Errorf("stored = %q", got)
	}
	if n, _ := st.GorunfileVersions(t.Context(), "default"); n != 2 {
		t.Errorf("%d versions, want 2", n)
	}
}

// The editor script is served gzipped, and kept by browsers for its version.
func TestEditorScript(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	if page := get(t, a, "/tasks").Body.String(); !strings.Contains(page, static.EditorSrc()) || !strings.Contains(page, `data-editor="shell"`) {
		t.Fatal("the Tasks page doesn't load the editor for its fields")
	}
	req := get(t, a, static.EditorSrc())
	if req.Code != http.StatusOK || !strings.Contains(req.Header().Get("Cache-Control"), "immutable") || req.Body.Len() < 1000 {
		t.Errorf("script = %d, %v, %d bytes", req.Code, req.Header(), req.Body.Len())
	}
}

package websrv

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

// Tasks, bundles and schedules each live on their own page: generating, adding, reviewing unsaved
// ones and removing happen there, and Servers and Settings hold the rest.
func TestEachKindLivesOnItsOwnPage(t *testing.T) {
	a, path := newTestApp(t)
	t.Cleanup(a.stopScheduler)

	servers := get(t, a, "/config").Body.String()
	for _, gone := range []string{`action="/tasks/add"`, `action="/config/generate"`, "Add a bundle", "Add a schedule", "Load a Gorunfile"} {
		if strings.Contains(servers, gone) {
			t.Errorf("the Servers page still has %q", gone)
		}
	}
	if !strings.Contains(get(t, a, "/config/settings").Body.String(), "Load a Gorunfile") {
		t.Error("Settings has no file picker")
	}
	tabs := servers[strings.Index(servers, "data-section-tabs"):]
	if i, j := strings.Index(tabs, `href="/setup"`), strings.Index(tabs, `href="/config"`); i < 0 || j < 0 || i > j {
		t.Error("Get started is not the first tab")
	}

	withModel(a, "[tasks.nginx]\ncmd = \"apt-get install -y nginx\"\ncheck = \"false\"\nverify = \"true\"\n")
	if loc := post(t, a, "/config/generate", url.Values{"request": {"install nginx"}, "file": {path}}).Header().Get("Location"); !strings.HasPrefix(loc, "/tasks?") {
		t.Errorf("generating goes back to %q, want the Tasks page", loc)
	}
	tasks := get(t, a, "/tasks").Body.String()
	if !strings.Contains(tasks, "Not saved yet") || !strings.Contains(tasks, `name="back" value="/tasks"`) {
		t.Error("the Tasks page doesn't show the generated task to review and save")
	}
	if loc := post(t, a, "/config/save", url.Values{"back": {"/tasks"}}).Header().Get("Location"); !strings.HasPrefix(loc, "/tasks?") {
		t.Errorf("saving from Tasks goes to %q", loc)
	}

	if loc := post(t, a, "/tasks/remove", url.Values{"name": {"nginx"}}).Header().Get("Location"); !strings.Contains(loc, "Removed") {
		t.Errorf("remove: %q", loc)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "tasks.nginx") {
		t.Errorf("the removed task is still in the file:\n%s", data)
	}
}

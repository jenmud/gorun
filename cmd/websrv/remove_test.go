package websrv

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

// The Tasks, Bundles and Schedules pages remove an item from its file at once, and refuse when
// the Gorunfile wouldn't load without it.
func TestPagesRemoveFromTheFile(t *testing.T) {
	a, path := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	src := "[tasks.hello]\ncmd = \"echo hi\"\n\n[tasks.bye]\ncmd = \"echo bye\"\n\n[bundles.greet]\ntasks = [\"hello\"]\n\n" +
		"[[schedule]]\nname = \"nightly\"\ncron = \"0 2 * * *\"\ntarget = \"bye\"\n\n[servers.hosts.local-1]\ntasks = [\"hello\"]\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.loadConfig(path); err != nil {
		t.Fatal(err)
	}
	for page, want := range map[string]string{"/tasks": `action="/tasks/remove"`, "/bundles": `action="/bundles/remove"`, "/schedules": `action="/schedules/remove"`} {
		if !strings.Contains(get(t, a, page).Body.String(), want) {
			t.Errorf("%s has no Remove button", page)
		}
	}

	// hello is used by local-1 and the bundle: removing it would break the file
	rec := post(t, a, "/tasks/remove", url.Values{"name": {"hello"}})
	if msg, bad := flashOf(t, rec.Header().Get("Location")); !bad {
		t.Errorf("removing a task in use: %q", msg)
	}
	for _, step := range []struct{ action, name string }{{"/schedules/remove", "nightly"}, {"/bundles/remove", "greet"}, {"/tasks/remove", "bye"}} {
		rec := post(t, a, step.action, url.Values{"name": {step.name}})
		if msg, bad := flashOf(t, rec.Header().Get("Location")); bad || !strings.Contains(msg, "Removed") {
			t.Errorf("%s %s: %q (bad %v)", step.action, step.name, msg, bad)
		}
		if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, strings.TrimSuffix(step.action, "/remove")+"?") {
			t.Errorf("%s comes back to %q", step.action, loc)
		}
	}
	data, _ := os.ReadFile(path)
	for _, gone := range []string{"nightly", "greet", "bye"} {
		if strings.Contains(string(data), gone) {
			t.Errorf("%s is still in the file:\n%s", gone, data)
		}
	}
	if !strings.Contains(string(data), "[tasks.hello]") {
		t.Errorf("hello was removed:\n%s", data)
	}
}

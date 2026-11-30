package websrv

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/store"
)

// A task's edit page lists the versions that changed it, each with the diff of that task alone,
// and restores it as it was in one of them, saved as a new version.
func TestTaskAndBundleEditShowTheirHistoryAndRestore(t *testing.T) {
	a, st := newStoredApp(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	task := func(cmd string) string {
		return "[tasks.hello]\nlocal = true\ncmd = \"" + cmd + "\"\ncheck = \"false\"\nverify = \"true\"\n[bundles.b]\ntasks = [\"hello\"]\n"
	}
	for i, text := range []string{
		task("echo one"),
		"title = \"other change\"\n" + task("echo one"), // doesn't touch the task
		task("echo two"),
		task("echo three"),
	} {
		if _, err := st.SaveGorunfile(ctx, store.DefaultGorunfile, text, at.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.loadConfig(gorun.StoredPath(store.DefaultGorunfile)); err != nil {
		t.Fatal(err)
	}
	list, _ := st.GorunfileHistory(ctx, store.DefaultGorunfile)
	first := list[3] // the version that added the task with "echo one"

	page := get(t, a, "/tasks?edit=hello").Body.String()
	for _, want := range []string{"History of task", "Restore this version", "+ cmd = &#34;echo three&#34;", "- cmd = &#34;echo two&#34;"} {
		if !strings.Contains(page, want) {
			t.Errorf("the task's edit page lacks %q", want)
		}
	}
	// three changes to the task: added, then two edits; the title-only save isn't one of them
	if n := strings.Count(page, "Restore this version"); n != 2 {
		t.Errorf("restorable versions = %d, want 2 (the current one isn't)", n)
	}

	rec := postForm(t, a, "/tasks/restore", url.Values{"name": {"hello"}, "id": {itoa(first.ID)}})
	if msg := flashOfRec(t, rec); !strings.Contains(msg, "Restored task hello") {
		t.Fatalf("restore = %q", msg)
	}
	if a.cfg.Tasks["hello"].Cmd != "echo one" {
		t.Errorf("after restore cmd = %q, want echo one", a.cfg.Tasks["hello"].Cmd)
	}
	if n, _ := st.GorunfileVersions(ctx, store.DefaultGorunfile); n != 6 {
		t.Errorf("versions = %d, want 6 with the restore saved", n)
	}

	if !strings.Contains(get(t, a, "/bundles?edit=b").Body.String(), "History of bundle") {
		t.Error("the bundle's edit page has no history")
	}
}

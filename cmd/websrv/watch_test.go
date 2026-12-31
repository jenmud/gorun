package websrv

import (
	"context"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// watchSrc has a watched bundle on local-1, with a step to change, one that is done and one
// without a check; db doesn't have the bundle.
const watchSrc = `[tasks.site]
description = "Copy site files"
cmd = "touch MARK"
check = "test -f MARK"
local = true

[tasks.port]
cmd = "true"
check = "true"
local = true

[tasks.reload]
cmd = "touch MARK.reloaded"
local = true

[tasks.other]
cmd = "true"
check = "false"
local = true

[bundles.base]
watch = true
tasks = ["site", "port", "reload"]

[servers.hosts.local-1]
tasks = ["@base", "other"]

[servers.hosts.db]
tasks = ["other"]
`

func newWatchApp(t *testing.T, src string) (*app, string, string) {
	t.Helper()
	a, path := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	mark := filepath.Join(t.TempDir(), "mark")
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(src, "MARK", mark)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.loadConfig(path); err != nil {
		t.Fatal(err)
	}
	return a, path, mark
}

// check runs the checks due at now, and reports whether there was one.
func check(t *testing.T, a *app, now time.Time) bool {
	t.Helper()
	a.mu.Lock()
	before := a.watches[0].last
	a.mu.Unlock()
	a.watchTick(context.Background(), now)
	a.mu.Lock()
	started := a.watches[0].running != "" || a.watches[0].last != before
	a.mu.Unlock()
	waitFor(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.watches[0].running == "" && len(a.runs) == 0
	})
	a.notifier.wg.Wait()
	return started
}

func wants(t *testing.T, when, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("%s: no %q in %s", when, w, body)
		}
	}
}

func TestWatchedBundleIsCheckedEveryDay(t *testing.T) {
	a, path, mark := newWatchApp(t, watchSrc)
	ctx := context.Background()
	rc := &received{}
	srv := httptest.NewServer(rc)
	defer srv.Close()
	if _, err := a.store.AddWebhook(ctx, store.Webhook{Name: "ops", URL: srv.URL, Format: "slack", Events: []string{notifyStarted, notifyFinished}}); err != nil {
		t.Fatal(err)
	}
	posts := func() int { rc.mu.Lock(); defer rc.mu.Unlock(); return len(rc.reqs) }
	now := time.Now()

	if !check(t, a, now) {
		t.Fatal("a bundle just watched wasn't checked")
	}
	live := get(t, a, "/").Body.String()
	wants(t, "drifted", live, "local-1 needs 1 change", "1 of 3 steps has no check", "Run 2 steps", "Ready when you are")
	if strings.Contains(live, "data-run=") {
		t.Error("the daily check shows as a run too")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the check changed the server")
	}
	if posts() != 1 || rc.reqs[0].Header.Get("X-Gorun-Event") != notifyOutdated {
		t.Fatalf("%d posts, want only the outdated one", posts())
	}
	wants(t, "message", string(rc.body[0]), "local-1 needs 1 change (Copy site files)", "1 of 3 steps has no check")

	if check(t, a, now) {
		t.Error("checked twice in a day")
	}
	if !check(t, a, now.AddDate(0, 0, 1)) || posts() != 1 {
		t.Errorf("the next day: %d posts, want a check and no second message about the same step", posts())
	}
	post(t, a, "/clear", nil)
	wants(t, "cleared", get(t, a, "/").Body.String(), "local-1 needs 1 change")

	// a restart shows the last check again instead of making another
	b := &app{store: a.store, hub: a.hub, runs: map[string]context.CancelFunc{}}
	if err := b.loadConfig(path); err != nil {
		t.Fatal(err)
	}
	check(t, b, now)
	if b.watches[0].last != a.watches[0].last {
		t.Error("checked again after a restart")
	}
	wants(t, "restarted", get(t, b, "/").Body.String(), "local-1 needs 1 change", "Copy site files", "1 of 3 steps has no check")

	// running the changes makes gorun look again
	changes, _ := a.dash.Changes(a.watches[0].last)
	if len(changes) != 1 || !slices.Equal(changes[0].Tasks, []string{"site", "port", "reload"}) {
		t.Fatalf("changes = %+v", changes)
	}
	cfg, servers, err := planAgain(a.newConfig(), path, changes)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Recorder = a
	a.launch(cfg, "web", servers)
	waitFor(t, func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.watches[0].again && len(a.runs) == 0 })
	if !check(t, a, now.AddDate(0, 0, 1)) {
		t.Error("not checked again after the run")
	}
	wants(t, "put right", get(t, a, "/").Body.String(), "Nothing to change on 1 server", "1 of 3 steps has no check")

	// switched off on the Bundles page, the line goes
	post(t, a, "/bundles/edit", url.Values{"name": {"base"}, "tasks": {"site, port, reload"}, "edit_mode": {"form"}})
	if cfg, _ := os.ReadFile(path); strings.Contains(string(cfg), "watch") || len(a.watches) != 0 || len(a.dash.Watches) != 0 {
		t.Errorf("still watched: %s", cfg)
	}
}

func TestWatchSaysWhatItCannotTell(t *testing.T) {
	for name, c := range map[string]struct {
		src       string
		want, not string
	}{
		"all checked":  {strings.Replace(watchSrc, `"site", "port", "reload"`, `"port"`, 1), "Your server is as it should be", "no check"},
		"every time":   {strings.Replace(strings.Replace(watchSrc, `"site", "port", "reload"`, `"port", "reload"`, 1), "touch MARK.reloaded\"", "true\"\ncheck = \"false\"", 1), "Your server is as it should be", "local-1 needs"},
		"none checked": {strings.Replace(watchSrc, `"site", "port", "reload"`, `"reload"`, 1), "tell if your servers are up to date", "as it should be"},
		"check breaks": {strings.Replace(strings.Replace(watchSrc, `"site", "port", "reload"`, `"port"`, 1), "check = \"true\"", "check = \"sleep 5\"\ntimeout = \"50ms\"", 1), "local-1 couldn", "as it should be"},
	} {
		a, _, _ := newWatchApp(t, c.src)
		check(t, a, time.Now())
		live := get(t, a, "/").Body.String()
		wants(t, name, live, c.want)
		if strings.Contains(live, c.not) {
			t.Errorf("%s: says %q", name, c.not)
		}
	}
	a, _, _ := newWatchApp(t, strings.Replace(watchSrc, `["@base", "other"]`, `["other"]`, 1))
	a.watchTick(context.Background(), time.Now())
	wants(t, "no server", get(t, a, "/").Body.String(), "No server runs @base")
	if len(a.runs) != 0 || a.watches[0].running != "" {
		t.Error("checked servers that don't have the bundle")
	}
}

func TestWatchWaitsForARun(t *testing.T) {
	a, path, _ := newWatchApp(t, watchSrc)
	a.applyEvent(eventJSON(t, store.Event{Type: "process_started", GorunUUID: "deploy", StartedAt: time.Now().Format(time.RFC3339Nano), Origin: &store.Origin{Gorunfile: path}}))
	a.watchTick(context.Background(), time.Now())
	if a.watches[0].running != "" {
		t.Error("checked while a run was changing the servers")
	}
	a.applyEvent(eventJSON(t, store.Event{Type: "process_finished", GorunUUID: "deploy", Success: true}))
	if !check(t, a, time.Now()) {
		t.Error("not checked once the run ended")
	}
}

// A failed step tried again on Live moves its own card, and gorun looks again when that ends too.
func TestWatchLooksAgainAfterARetry(t *testing.T) {
	a, path, mark := newWatchApp(t, watchSrc)
	check(t, a, time.Now())
	o := &store.Origin{Gorunfile: path}
	for _, ev := range []store.Event{
		{Type: "process_started", GorunUUID: "deploy", StartedAt: time.Now().Format(time.RFC3339Nano), Origin: o},
		{Type: "plan", GorunUUID: "deploy", Server: "local-1", Tasks: []string{"site"}},
		{Type: "task", GorunUUID: "deploy", Server: "local-1", Task: "site", State: store.StateFailed},
		{Type: "process_finished", GorunUUID: "deploy"},
	} {
		a.applyEvent(eventJSON(t, ev))
	}
	check(t, a, time.Now())
	if !a.dash.StartRetry("deploy", "local-1", "retry") {
		t.Fatal("the retry didn't start")
	}
	a.watchTick(context.Background(), time.Now().AddDate(0, 0, 1))
	if a.watches[0].running != "" {
		t.Error("checked during a retry")
	}
	if err := os.WriteFile(mark, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a.applyEvent(eventJSON(t, store.Event{Type: "task", GorunUUID: "retry", Server: "local-1", Task: "site", State: store.StateDone}))
	a.applyEvent(eventJSON(t, store.Event{Type: "process_finished", GorunUUID: "retry", Success: true}))
	if !check(t, a, time.Now()) {
		t.Error("not checked again after the retry")
	}
	wants(t, "after the retry", get(t, a, "/").Body.String(), "Nothing to change on 1 server")
}

func TestWatchSlot(t *testing.T) {
	zone := time.FixedZone("x", 10*3600)
	for in, want := range map[int]int{6: 30, 7: 31, 23: 31} {
		if got := watchSlot(time.Date(2026, 12, 31, in, 0, 0, 0, zone)); got.Day() != want || got.Hour() != watchHour {
			t.Errorf("at %d:00 the check was due %v", in, got)
		}
	}
}

// outdated is one server with n steps to change.
func outdated(name string, n int) []ui.Outdated {
	return []ui.Outdated{{Server: name, Tasks: make([]string, n), Titles: slices.Repeat([]string{"t"}, n)}}
}

func TestOutdatedMessageStaysShort(t *testing.T) {
	a, b := outdated("a", 1), outdated("b", 7)
	run := hookRun{Outdated: append(slices.Repeat(outdated("x", 1), 9), append(a, b...)...)}
	if got := outdatedText(run); !strings.HasSuffix(got, "and 1 more to change.") {
		t.Errorf("message = %q", got)
	}
	if got := outdatedText(hookRun{Outdated: b, note: "The other 3 servers are fine."}); got != "gorun: b needs 7 changes (t, t, t, t, t, and 2 more). The other 3 servers are fine." {
		t.Errorf("message = %q", got)
	}
}

// Every stored Gorunfile's bundles are checked, not only the open one's.
func TestStoredGorunfilesAreWatchedToo(t *testing.T) {
	a, st := newStoredApp(t)
	src := strings.ReplaceAll(watchSrc, "MARK", filepath.Join(t.TempDir(), "mark"))
	for _, name := range []string{store.DefaultGorunfile, "web"} {
		if _, err := st.SaveGorunfile(context.Background(), name, src, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.reloadConfig(); err != nil {
		t.Fatal(err)
	}
	a.refreshBackground()
	a.watchTick(context.Background(), time.Now())
	waitFor(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.watches) == 2 && a.watches[0].last != "" && a.watches[1].last != "" && len(a.runs) == 0
	})
	live := get(t, a, "/").Body.String()
	wants(t, "two Gorunfiles", live, `name="changes"`, "open web")
	if n := strings.Count(live, "local-1 needs 1 change"); n != 2 {
		t.Errorf("%d lines, want one for each Gorunfile", n)
	}

	if err := st.DeleteGorunfile(context.Background(), "web"); err != nil {
		t.Fatal(err)
	}
	a.refreshBackground()
	if len(a.watches) != 1 || strings.Count(get(t, a, "/").Body.String(), "local-1 needs 1 change") != 1 {
		t.Error("a deleted Gorunfile is still watched")
	}
}

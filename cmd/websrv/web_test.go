package websrv

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/store"
)

// newTestApp returns an app over a temporary Gorunfile with one task and one server.
func newTestApp(t *testing.T) (*app, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "Gorunfile")
	src := "[tasks.hello]\ncmd = \"echo hi\"\n\n[servers.hosts.local-1]\ntasks = [\"hello\"]\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "gorun.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	a := &app{
		store: st,
		hub:   &hub{clients: map[chan string]struct{}{}},
		runs:  map[string]context.CancelFunc{},
	}
	if err := a.loadConfig(path); err != nil {
		t.Fatal(err)
	}
	return a, path
}

// get and post run one request against the app's routes and return the recorded response.
func get(t *testing.T, a *app, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func post(t *testing.T, a *app, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	return rec
}

func TestPagesRenderTheLoadedFile(t *testing.T) {
	a, _ := newTestApp(t)

	for path, want := range map[string]string{
		"/run":     "local-1",
		"/config":  "hello",
		"/history": "No runs saved yet",
	} {
		rec := get(t, a, path)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: status %d", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("GET %s: body does not contain %q", path, want)
		}
	}
}

func TestRemoveThenSaveRewritesTheFile(t *testing.T) {
	a, path := newTestApp(t)

	rec := post(t, a, "/config/remove", url.Values{"kind": {kindTask}, "name": {"hello"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("remove: status %d", rec.Code)
	}
	if len(a.pending) != 1 {
		t.Fatalf("pending = %d changes, want 1", len(a.pending))
	}
	if body := get(t, a, "/config").Body.String(); !strings.Contains(body, "Remove task hello") {
		t.Error("config page does not list the pending removal")
	}

	if rec := post(t, a, "/config/save", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("save: status %d", rec.Code)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "[tasks.hello]") {
		t.Errorf("saved file still defines the task:\n%s", data)
	}
	if len(a.pending) != 0 {
		t.Errorf("pending = %d changes after save, want 0", len(a.pending))
	}
}

func TestAddRefusesAnExistingName(t *testing.T) {
	a, _ := newTestApp(t)

	rec := post(t, a, "/config/add", url.Values{
		"kind": {kindTask},
		"name": {"hello"},
		"cmd":  {"echo again"},
		"file": {a.cfg.Path},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("add: status %d", rec.Code)
	}
	if len(a.pending) != 0 {
		t.Errorf("a duplicate task was queued: %v", a.pending)
	}
}

func TestPatchFramesEachLine(t *testing.T) {
	got := patch("#dashboard", "<p>one</p>\n<p>two</p>")
	want := "event: datastar-patch-elements\n" +
		"data: mode inner\n" +
		"data: selector #dashboard\n" +
		"data: elements <p>one</p>\n" +
		"data: elements <p>two</p>\n\n"
	if got != want {
		t.Errorf("patch =\n%q\nwant\n%q", got, want)
	}
}

func TestHistoryTaskDetailShowsEverythingSaved(t *testing.T) {
	a, _ := newTestApp(t)
	ctx := context.Background()
	st := a.store
	if err := st.CreateRun(ctx, "run-1", "deploy", "box", 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := st.AddServer(ctx, "run-1", "web-1", "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTask(ctx, "run-1", "web-1", "build", 2, "make build", "built ok", "warn: old", 0, 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := st.SetTaskEnvVars(ctx, "run-1", "web-1", "build", map[string]string{"STAGE": "prod"}, map[string]any{"release": "v1"}); err != nil {
		t.Fatal(err)
	}

	page := get(t, a, "/history/run-1").Body.String()
	if !strings.Contains(page, "task-0-0") || strings.Contains(page, "built ok") {
		t.Fatal("a passed task should load its detail on demand")
	}

	rec := get(t, a, "/history/run-1/task?server=web-1&name=build&el=task-0-0")
	if rec.Code != http.StatusOK {
		t.Fatalf("task detail: status %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"selector #task-0-0", "$ make build", "built ok", "warn: old", "STAGE", "prod", "&#34;release&#34;", "1.5s", "10.0.0.1"} {
		if !strings.Contains(body, want) {
			t.Errorf("task detail does not contain %q", want)
		}
	}

	if rec := get(t, a, "/history/run-1/task?server=web-1&name=build&el=x%20y"); rec.Code != http.StatusNotFound {
		t.Errorf("bad element id: status %d, want 404", rec.Code)
	}
}

func TestConfigPickerListsFolder(t *testing.T) {
	a, path := newTestApp(t)
	dir := filepath.Dir(path)
	if err := os.Mkdir(filepath.Join(dir, "inventory"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden-dotfile"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	body := get(t, a, "/config/settings?dir="+url.QueryEscape(dir)).Body.String()
	for _, want := range []string{"inventory/", "Gorunfile", "gorun.db"} {
		if !strings.Contains(body, want) {
			t.Errorf("picker does not list %q", want)
		}
	}
	if strings.Contains(body, ".hidden-dotfile") {
		t.Error("picker lists a hidden file")
	}
}

func TestHistoryExplainsAServerThatCouldNotRun(t *testing.T) {
	a, _ := newTestApp(t)
	ctx := context.Background()
	st := a.store
	_ = st.CreateRun(ctx, "run-x", "deploy", "box", 1, time.Now())
	_ = st.AddServer(ctx, "run-x", "web-1", "10.0.0.1")
	_ = st.PlanTask(ctx, "run-x", "web-1", "build")
	_ = st.PlanTask(ctx, "run-x", "web-1", "deploy")
	_ = st.SetServerError(ctx, "run-x", "web-1", "dial tcp 10.0.0.1:22: connection refused")
	_ = st.FinishRun(ctx, "run-x", false, 2, 2, 0, time.Second, time.Now())

	body := get(t, a, "/history/run-x").Body.String()
	for _, want := range []string{"connection refused", "Could not run on this server", "Its 2 tasks did not run.", "not run", "build", "deploy"} {
		if !strings.Contains(body, want) {
			t.Errorf("history detail does not contain %q", want)
		}
	}
	if strings.Contains(body, "no tasks") {
		t.Error("a server with planned tasks must not say it has none")
	}
}

func TestHistoryListsTasksSlowestFirst(t *testing.T) {
	a, _ := newTestApp(t)
	ctx := context.Background()
	st := a.store
	_ = st.CreateRun(ctx, "run-s", "t", "box", 1, time.Now())
	_ = st.AddServer(ctx, "run-s", "web-1", "")
	for name, d := range map[string]time.Duration{"quick": time.Millisecond, "slowest": 9 * time.Second, "medium": time.Second} {
		_ = st.UpsertTask(ctx, "run-s", "web-1", name, 2, "", "", "", 0, d)
	}
	body := get(t, a, "/history/run-s").Body.String()
	i, j, k := strings.Index(body, ">slowest<"), strings.Index(body, ">medium<"), strings.Index(body, ">quick<")
	if !(i > 0 && i < j && j < k) {
		t.Errorf("task order = slowest@%d medium@%d quick@%d, want slowest first", i, j, k)
	}
}

func TestStatsTasksLinkOnlyToThisGorunfile(t *testing.T) {
	a, _ := newTestApp(t)
	ctx := context.Background()
	st := a.store
	_ = st.CreateRun(ctx, "run-o", "t", "box", 1, time.Now())
	_ = st.AddServer(ctx, "run-o", "local-1", "")
	_ = st.UpsertTask(ctx, "run-o", "local-1", "hello", 2, "", "", "", 0, time.Second)
	_ = st.UpsertTask(ctx, "run-o", "local-1", "elsewhere", 3, "", "", "", 2, 9*time.Second)
	_ = st.FinishRun(ctx, "run-o", false, 2, 1, 0, 10*time.Second, time.Now())

	d, err := a.statsData(ctx, statsQuery{Range: "7d", From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Minute), Zone: time.UTC}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	link := map[string]bool{}
	for _, tk := range d.Tasks {
		link[tk.Name] = tk.Link
	}
	if !link["hello"] || link["elsewhere"] {
		t.Errorf("task links = %v, want hello linked and elsewhere, from another Gorunfile, not", link)
	}
	if d.Tasks[0].Name != "elsewhere" || d.Tasks[0].Exit != "2" {
		t.Errorf("the failing task should lead with its exit code: %+v", d.Tasks[0])
	}
}

func TestDependsOnPicksFromTheOtherTasks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Gorunfile")
	src := "[tasks.build]\ncmd = \"true\"\n[tasks.test]\ncmd = \"true\"\n[tasks.ship]\ncmd = \"true\"\ndepends_on = [\"build\"]\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := newTestApp(t)
	if err := a.loadConfig(path); err != nil {
		t.Fatal(err)
	}
	body := get(t, a, "/tasks?edit=ship").Body.String()
	form := body[strings.Index(body, `action="/tasks/edit"`):]
	form = form[:strings.Index(form, "</form>")]
	for _, want := range []string{"data-chip-select", `name="depends_on" value="build"`, `<option value="build">`, `<option value="test">`} {
		if !strings.Contains(form, want) {
			t.Errorf("the edit form has no %s", want)
		}
	}
	if strings.Contains(form, `<option value="ship">`) {
		t.Error("ship is offered as its own dependency")
	}

	// the field posts as before: comma separated
	post(t, a, "/tasks/edit", url.Values{"name": {"ship"}, "cmd": {"true"}, "depends_on": {"build, test"}})
	if got := a.cfg.Tasks["ship"].DependsOn; !slices.Equal(got, []string{"build", "test"}) {
		t.Errorf("depends_on = %v, want [build test]", got)
	}
}

func TestEditTaskDistributionParts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Gorunfile")
	src := "[tasks.jj]\nsudo = true\n[tasks.jj.arch]\ncmd = \"pacman -S --noconfirm jujutsu\"\n[tasks.jj.debian]\ncmd = \"apt-get install -y jj\"\ntimeout = \"10m\"\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := newTestApp(t)
	if err := a.loadConfig(path); err != nil {
		t.Fatal(err)
	}
	body := get(t, a, "/tasks?edit=jj").Body.String()
	for _, want := range []string{"Per distribution", "[tasks.jj.arch]", "pacman -S --noconfirm jujutsu", `name="redhat_cmd"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the edit form has no %s", want)
		}
	}

	form := url.Values{"name": {"jj"}, "sudo": {"on"},
		"arch_cmd": {"pacman -S --noconfirm jujutsu"}, "arch_check": {""}, "arch_verify": {"jj version"},
		"debian_cmd": {""}, "debian_check": {""}, "debian_verify": {""},
		"redhat_cmd": {"dnf install -y jj"}, "redhat_check": {""}, "redhat_verify": {""},
		"alpine_cmd": {""}, "alpine_check": {""}, "alpine_verify": {""}}
	post(t, a, "/tasks/edit", form)
	jj := a.cfg.Tasks["jj"]
	if jj.Arch == nil || jj.Arch.Verify != "jj version" {
		t.Errorf("arch part = %+v, want its verify changed", jj.Arch)
	}
	if jj.RedHat == nil || jj.RedHat.Cmd != "dnf install -y jj" {
		t.Errorf("redhat part = %+v, want the new command", jj.RedHat)
	}
	if jj.Debian == nil || jj.Debian.Cmd != "" || jj.Debian.Timeout != 10*time.Minute {
		t.Errorf("debian part = %+v, want its command cleared and its timeout kept", jj.Debian)
	}
	if jj.Alpine != nil {
		t.Errorf("alpine part = %+v, want none", jj.Alpine)
	}
}

// Every page carries the Gorunfile's keys for the editor's completion, as JSON it can read, and
// the Help page lists them.
func TestPagesCarryTheGorunfileKeys(t *testing.T) {
	a, _ := newTestApp(t)
	body := get(t, a, "/tasks").Body.String()
	const open = `<script type="application/json" id="gorunfile-keys">`
	i := strings.Index(body, open)
	if i < 0 {
		t.Fatal("no gorunfile-keys script")
	}
	raw := body[i+len(open):]
	raw = raw[:strings.Index(raw, "</script>")]
	var tables []struct {
		Path string                  `json:"path"`
		Keys []struct{ Name string } `json:"keys"`
	}
	if err := json.Unmarshal([]byte(raw), &tables); err != nil {
		t.Fatalf("keys don't parse: %v\n%.200s", err, raw)
	}
	if len(tables) < 10 {
		t.Errorf("%d tables", len(tables))
	}
	help := get(t, a, "/help").Body.String()
	for _, want := range []string{`id="options"`, "Every Gorunfile option", "depends_on", "[[schedule]]"} {
		if !strings.Contains(help, want) {
			t.Errorf("Help has no %s", want)
		}
	}
}

// History deletes the runs ticked, and trims to the number asked for, never a run still going.
func TestHistoryDeletesPickedRunsAndTrims(t *testing.T) {
	a, _ := newTestApp(t)
	ctx := context.Background()
	st := a.store
	start := time.Now().Add(-time.Hour)
	for i, id := range []string{"r1", "r2", "r3", "r4", "r5"} {
		_ = st.CreateRun(ctx, id, "run "+id, "box", 1, start.Add(time.Duration(i)*time.Minute))
		if id != "r5" { // r5, the newest, is still going
			_ = st.FinishRun(ctx, id, true, 1, 0, 0, time.Second, start.Add(time.Duration(i)*time.Minute+time.Second))
		}
	}
	ids := func() []string {
		runs, _ := a.runList(ctx)
		var out []string
		for _, r := range runs {
			out = append(out, r.ID)
		}
		return out
	}
	page := get(t, a, "/history").Body.String()
	for _, want := range []string{`name="run" value="r1"`, `name="keep"`, "Delete selected"} {
		if !strings.Contains(page, want) {
			t.Errorf("History has no %s", want)
		}
	}

	post(t, a, "/runs/delete", url.Values{"run": {"r2", "r5"}})
	if got := ids(); !slices.Equal(got, []string{"r5", "r4", "r3", "r1"}) {
		t.Errorf("after deleting r2 and r5 (still going): %v", got)
	}
	post(t, a, "/runs/truncate", url.Values{"keep": {"0"}})
	if got := ids(); !slices.Equal(got, []string{"r5"}) {
		t.Errorf("after keeping 0: %v, want only r5, which is still going", got)
	}
	if rec := post(t, a, "/runs/truncate", url.Values{"keep": {"-1"}}); !strings.Contains(rec.Header().Get("Location"), "whole+number") {
		t.Errorf("keep -1 was accepted: %s", rec.Header().Get("Location"))
	}
}

func TestTasksAndBundlesPages(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Gorunfile")
	src := `[tasks.build]
cmd = "make build"
local = true
description = "Build it"
[tasks.ship]
cmd = "make ship"
sudo = true
depends_on = ["build"]
[bundles.release]
description = "Build and ship"
tasks = ["build", "ship"]
[bundles.all]
tasks = ["@release"]
[servers.hosts.local-1]
tasks = ["build"]
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := newTestApp(t)
	if err := a.loadConfig(path); err != nil {
		t.Fatal(err)
	}

	tasks := get(t, a, "/tasks").Body.String()
	for _, want := range []string{"make ship", "Build it", "sudo", "depends on build", "@release", "local-1", "Timeout"} {
		if !strings.Contains(tasks, want) {
			t.Errorf("tasks page does not contain %q", want)
		}
	}
	bundles := get(t, a, "/bundles").Body.String()
	for _, want := range []string{"@release", "@all", "Build and ship", "Run this bundle", "/run?bundle=release"} {
		if !strings.Contains(bundles, want) {
			t.Errorf("bundles page does not contain %q", want)
		}
	}
	if run := get(t, a, "/run?bundle=release").Body.String(); !strings.Contains(run, `value="release" checked`) {
		t.Error("run page does not tick the bundle it was sent")
	}
	// every page's menu has Set up and Check; the pages they group show their tabs
	for _, p := range []string{"/", "/run", "/tasks", "/bundles", "/history", "/config", "/lint"} {
		body := get(t, a, p).Body.String()
		if !strings.Contains(body, `href="/config"`) || !strings.Contains(body, `href="/doctor"`) {
			t.Errorf("%s does not link Set up and Check", p)
		}
		grouped := p == "/tasks" || p == "/bundles" || p == "/config"
		if has := strings.Contains(body, `href="/schedules"`) && strings.Contains(body, `href="/catalog"`); has != grouped {
			t.Errorf("%s shows the Set up tabs: %v, want %v", p, has, grouped)
		}
		if has := strings.Contains(body, `href="/lint"`); has != (p == "/lint") {
			t.Errorf("%s shows the Check tabs: %v, want %v", p, has, p == "/lint")
		}
	}
}

func TestRunHow(t *testing.T) {
	for _, c := range []struct {
		form         url.Values
		force, check bool
		bad          bool
	}{
		{form: url.Values{}},
		{form: url.Values{"how": {"check"}}, check: true},
		{form: url.Values{"how": {"force"}}, force: true},
		{form: url.Values{"check": {"on"}}, check: true}, // the form before how
		{form: url.Values{"force": {"on"}}, force: true},
		{form: url.Values{"how": {"force"}, "check": {"on"}}, bad: true},
	} {
		r := httptest.NewRequest(http.MethodPost, "/run", strings.NewReader(c.form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		force, check, err := runHow(r)
		if force != c.force || check != c.check || (err != nil) != c.bad {
			t.Errorf("runHow(%v) = %v, %v, %v", c.form, force, check, err)
		}
	}
}

func TestRunRefusesTasksAndBundlesTogether(t *testing.T) {
	a, _ := newTestApp(t)
	rec := post(t, a, "/run", url.Values{"server": {"local-1"}, "task": {"hello"}, "bundle": {"x"}})
	// Without NATS the run is refused first; either way nothing may start.
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status %d", rec.Code)
	}
	if len(a.runs) != 0 {
		t.Errorf("a run started: %v", a.runs)
	}
}

func TestPlanRunUsesTickedTasksInPlaceOfTheServerList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Gorunfile")
	src := `[tasks.own]
local = true
cmd = "echo own"

[tasks.extra]
local = true
cmd = "echo extra"

[tasks.remote]
cmd = "uptime"

[servers.hosts.local]
hostname = "localhost"
tasks = ["own"]

[servers.hosts.web]
hostname = "web.example"
ssh.username = "deploy"
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	_, servers, err := planRun(&gorun.Config{}, path, []string{"local"}, []string{"extra"}, nil)
	if err != nil {
		t.Fatalf("a ticked task the server doesn't list should still run: %v", err)
	}
	if got := servers[0].Tasks; len(got) != 1 || got[0].Name != "extra" {
		t.Errorf("tasks = %v, want only extra", got)
	}

	if _, servers, err = planRun(&gorun.Config{}, path, []string{"local"}, nil, nil); err != nil || servers[0].Tasks[0].Name != "own" {
		t.Errorf("with nothing ticked the server's own list should run: %v %v", servers, err)
	}

	if _, _, err := planRun(&gorun.Config{}, path, []string{"local"}, []string{"remote"}, nil); err == nil || !strings.Contains(err.Error(), "Tick a server") {
		t.Errorf("an SSH-only task on a local server should be refused, got %v", err)
	}

	_, servers, err = planRun(&gorun.Config{}, path, nil, []string{"extra"}, nil)
	if err != nil || len(servers) != 1 || !servers[0].IsLocal() || servers[0].Tasks[0].Name != "extra" {
		t.Errorf("a local task should run here with no server ticked: %v %v", servers, err)
	}

	if _, _, err := planRun(&gorun.Config{}, path, nil, []string{"remote"}, nil); err == nil || !strings.Contains(err.Error(), "Tick a server") {
		t.Errorf("an SSH task with no server ticked should be refused, got %v", err)
	}

	_, servers, err = planRun(&gorun.Config{}, path, []string{"web"}, []string{"extra", "remote"}, nil)
	if err != nil || len(servers) != 2 {
		t.Fatalf("local and SSH tasks should run on this machine and the ticked server: %v %v", servers, err)
	}
	if servers[0].Name != "web" || servers[0].Tasks[0].Name != "remote" || !servers[1].IsLocal() || servers[1].Tasks[0].Name != "extra" {
		t.Errorf("servers = %+v", servers)
	}
}

// With no SSH server, the Run page says which tasks need local = true: the ticked ones, and the
// ones a local task depends on, which a local server would skip.
func TestPlanRunNamesTheTasksThatNeedLocal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Gorunfile")
	src := `[tasks.install-caddy]
cmd = "true"

[tasks.serve-stats]
local = true
cmd = "true"
depends_on = ["install-caddy"]

[servers.hosts.localhost]
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := planRun(&gorun.Config{}, path, nil, []string{"install-caddy"}, nil); err == nil || !strings.Contains(err.Error(), "no server that runs over SSH, and these tasks aren't marked Local: install-caddy") {
		t.Errorf("an SSH task with no SSH server = %v", err)
	}
	if _, _, err := planRun(&gorun.Config{}, path, []string{"localhost"}, []string{"serve-stats"}, nil); err == nil || !strings.Contains(err.Error(), "aren't marked Local: install-caddy (serve-stats depends on them)") {
		t.Errorf("a local task with an SSH dependency = %v", err)
	}
}

func TestLiveAndRunPagesAreSeparate(t *testing.T) {
	a, _ := newTestApp(t)

	live := get(t, a, "/").Body.String()
	for _, want := range []string{`id="dashboard"`, `href="/stats"`, "Start a run"} {
		if !strings.Contains(live, want) {
			t.Errorf("the live page does not contain %q", want)
		}
	}
	if strings.Contains(live, `action="/run"`) {
		t.Error("the live page should not have the run form")
	}

	run := get(t, a, "/run").Body.String()
	for _, want := range []string{`action="/run"`, "Run now", "local-1"} {
		if !strings.Contains(run, want) {
			t.Errorf("the run page does not contain %q", want)
		}
	}
	if strings.Contains(run, `id="dashboard"`) {
		t.Error("the run page should not have the live dashboard")
	}

	// a run that can't start goes back to the run page, with the reason
	rec := post(t, a, "/run", url.Values{"server": {"local-1"}, "force": {"1"}, "check": {"1"}})
	if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "/run?") {
		t.Errorf("a refused run should go back to /run, went to %q", loc)
	}
}

func TestTaskEventPushesAreCoalesced(t *testing.T) {
	a, _ := newTestApp(t)
	c := a.hub.add(false)
	defer a.hub.remove(c)

	send := func(js string) { a.applyEvent([]byte(js)) }
	send(`{"type":"process_started","gorun_uuid":"r1","title":"t","servers":["s1"]}`)
	if n := len(c); n != 1 {
		t.Fatalf("a new run should be pushed at once, got %d pushes", n)
	}
	start := time.Now()
	for i := range 50 {
		send(fmt.Sprintf(`{"type":"task","gorun_uuid":"r1","server":"s1","task":"t%d","state":1}`, i))
	}
	// a slow machine takes more than one interval to send them, and each may have its push
	most := 2 + int(time.Since(start)/pushInterval)
	time.Sleep(2 * pushInterval)
	if n := len(c) - 1; n < 1 || n > most {
		t.Errorf("50 task events should cost 1 to %d coalesced pushes, got %d", most, n)
	}
	send(`{"type":"process_finished","gorun_uuid":"r1","success":true}`)
	time.Sleep(10 * time.Millisecond)
	if n := len(c); n < 3 {
		t.Errorf("the end of a run should push the dashboard at once, got %d pushes in all", n)
	}
}

func TestWithoutAGorunfileOnlyLiveAndHistory(t *testing.T) {
	a, _ := newTestApp(t)
	a.noFile = true
	ctx := context.Background()
	_ = a.store.CreateRun(ctx, "run-1", "deploy", "box", 1, time.Now())
	_ = a.store.FinishRun(ctx, "run-1", true, 1, 0, 0, time.Second, time.Now())

	for _, page := range []string{"/", "/history"} {
		rec := get(t, a, page)
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d", page, rec.Code)
		}
		if !strings.Contains(body, `href="/history"`) {
			t.Errorf("%s should link to History", page)
		}
		for _, hidden := range []string{`href="/run"`, `href="/tasks"`, `href="/bundles"`, `href="/schedules"`, `href="/config"`, "Start a run"} {
			if strings.Contains(body, hidden) {
				t.Errorf("%s should not show %s without a Gorunfile", page, hidden)
			}
		}
	}

	// the pages that need a Gorunfile don't exist
	for _, page := range []string{"/run", "/tasks", "/bundles", "/schedules", "/config", "/config/edit", "/file"} {
		if rec := get(t, a, page); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s should not exist without a Gorunfile, got %d", page, rec.Code)
		}
	}
	for _, action := range []string{"/run", "/config/load", "/tasks/add", "/schedules/pause"} {
		if rec := post(t, a, action, url.Values{"server": {"local-1"}}); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s should not exist without a Gorunfile, got %d", action, rec.Code)
		}
	}

	// the same app with a Gorunfile shows everything
	a.noFile = false
	if body := get(t, a, "/").Body.String(); !strings.Contains(body, `href="/run"`) || !strings.Contains(body, `href="/config"`) {
		t.Error("with a Gorunfile, Run and Config should be in the menu")
	}
}

// A run that never finished and hasn't sent an event for an hour, such as one whose container
// restarted itself, shows as stopped reporting and can be deleted; one still sending events
// can't.
func TestHistoryDeletesRunsThatStoppedReporting(t *testing.T) {
	a, _ := newTestApp(t)
	ctx := context.Background()
	_ = a.store.CreateRun(ctx, "lost", "restart the app", "box", 1, time.Now().Add(-3*time.Hour))
	_ = a.store.CreateRun(ctx, "going", "still going", "box", 1, time.Now().Add(-3*time.Hour))
	a.store.Apply(ctx, &store.Event{Type: "task", GorunUUID: "going", Server: "s", Task: "t", State: store.StateRunning})

	page := get(t, a, "/history").Body.String()
	if !strings.Contains(page, "stopped reporting") || strings.Count(page, ">stopped reporting<") != 1 {
		t.Errorf("History doesn't show the lost run, and only it, as stopped reporting")
	}
	post(t, a, "/runs/delete", url.Values{"run": {"lost", "going"}})
	runs, _ := a.runList(ctx)
	if len(runs) != 1 || runs[0].ID != "going" {
		t.Fatalf("after deleting both: %+v, want only the run still sending events", runs)
	}
}

func TestHistoryMarksAStaleRunStopped(t *testing.T) {
	a, _ := newTestApp(t)
	ctx := context.Background()
	_ = a.store.CreateRun(ctx, "lost", "restart the app", "box", 1, time.Now().Add(-3*time.Hour))
	a.store.Apply(ctx, &store.Event{Type: "plan", GorunUUID: "lost", Server: "s", Tasks: []string{"t"}})

	if page := get(t, a, "/history/lost").Body.String(); !strings.Contains(page, "Mark as stopped") {
		t.Fatal("the run page of a run still shown as going has no Mark as stopped button")
	}
	if w := post(t, a, "/runs/lost/stop", nil); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/history/lost" {
		t.Fatalf("POST stop = %d to %q", w.Code, w.Header().Get("Location"))
	}
	page := get(t, a, "/history/lost").Body.String()
	if !strings.Contains(page, "stopped · stale") || !strings.Contains(page, "because it stopped reporting without finishing") || strings.Contains(page, "Mark as stopped") {
		t.Errorf("the run page doesn't show the run marked stopped and stale")
	}
	run, _ := a.store.GetRun(ctx, "lost")
	var b strings.Builder
	writeRunLine(&b, run.RunSummary)
	if !strings.Contains(b.String(), "stopped, stale") || !strings.Contains(b.String(), "marked stopped by hand") {
		t.Errorf("the assistant is told %q, want the run described as stopped because it went stale", b.String())
	}
	post(t, a, "/runs/delete", url.Values{"run": {"lost"}})
	if runs, _ := a.runList(ctx); len(runs) != 0 {
		t.Errorf("a run marked stopped could not be deleted: %+v", runs)
	}
}

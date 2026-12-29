package ui

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun/internal/store"
)

func TestDashboardPlanCarriesTaskMetadata(t *testing.T) {
	var state DashboardState
	state.Apply(store.Event{Type: "process_started", GorunUUID: "run-1", Title: "demo"})
	state.Apply(store.Event{
		Type:      "plan",
		GorunUUID: "run-1",
		Server:    "web-1",
		Tasks:     []string{"deploy"},
		TaskMeta: []store.TaskMeta{{
			Name:        "deploy",
			Description: "Deploy the app",
			Details:     "Replaces the running binary.",
			Rerun:       "unsafe",
		}},
	})

	process := state.Processes["run-1"]
	if process == nil {
		t.Fatal("expected the run in the dashboard")
	}
	server := process.Servers["web-1"]
	if server == nil {
		t.Fatal("expected the server in the dashboard")
	}
	task := server.Tasks["deploy"]
	if task == nil {
		t.Fatal("expected the task in the dashboard")
	}
	if task.Description != "Deploy the app" || task.Details != "Replaces the running binary." || task.Rerun != "unsafe" {
		t.Errorf("task metadata = %+v, want the plan's description, details and rerun value", task)
	}

	var buf bytes.Buffer
	if err := Dashboard(state).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Deploy the app", "Replaces the running binary.", "Not safe to rerun"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("dashboard output does not contain %q", want)
		}
	}
}

func TestDashboardShowsAttemptProgress(t *testing.T) {
	var state DashboardState
	state.Apply(store.Event{Type: "process_started", GorunUUID: "run-2", Title: "demo"})
	state.Apply(store.Event{
		Type:      "plan",
		GorunUUID: "run-2",
		Server:    "web-1",
		Tasks:     []string{"flaky"},
	})
	state.Apply(store.Event{
		Type:      "task",
		GorunUUID: "run-2",
		Server:    "web-1",
		Task:      "flaky",
		State:     1,
		Attempt:   2,
		Attempts:  3,
	})

	task := state.Processes["run-2"].Servers["web-1"].Tasks["flaky"]
	if task.Attempt != 2 || task.Attempts != 3 {
		t.Errorf("attempt = %d/%d, want 2/3", task.Attempt, task.Attempts)
	}

	var buf bytes.Buffer
	if err := Dashboard(state).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "attempt 2/3") {
		t.Error("dashboard output does not show the attempt progress")
	}
}

func TestDashboardShowsAServerThatCouldNotRun(t *testing.T) {
	var state DashboardState
	state.Apply(store.Event{Type: "process_started", GorunUUID: "run-1", Title: "demo"})
	state.Apply(store.Event{Type: "plan", GorunUUID: "run-1", Server: "web-1", Tasks: []string{"a", "b"}})
	state.Apply(store.Event{Type: "server_error", GorunUUID: "run-1", Server: "web-1", Error: "dial tcp 10.0.0.1:22: connection refused"})
	state.Apply(store.Event{Type: "process_finished", GorunUUID: "run-1", Failed: 2})

	p := state.Processes["run-1"]
	if !processHasFailed(p) || serversFailed(p) != 1 {
		t.Fatalf("failed = %v, servers failed = %d, want the run marked failed", processHasFailed(p), serversFailed(p))
	}
	var buf bytes.Buffer
	if err := Dashboard(state).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	for _, want := range []string{"connection refused", "could not run its tasks", "Its 2 tasks did not run.", "not run", `href="/assistant?run=run-1"`, "Ask the assistant"} {
		if !strings.Contains(html, want) {
			t.Errorf("dashboard does not contain %q", want)
		}
	}
	if strings.Contains(html, "pending") {
		t.Error("tasks that will never run must not read as pending")
	}
	if strings.Contains(html, "<details data-key=\"run-1\" class=\"group/run overflow-hidden rounded-2xl border border-red-900/50 bg-red-950/10\" open") {
		t.Error("a run should start collapsed")
	}
}

func TestFinishedRunListsSlowestTaskFirst(t *testing.T) {
	var state DashboardState
	state.Apply(store.Event{Type: "plan", GorunUUID: "r", Server: "s", Tasks: []string{"fast", "slow", "mid"}})
	for name, d := range map[string]int64{"fast": 1, "slow": 9, "mid": 5} {
		state.Apply(store.Event{Type: "task", GorunUUID: "r", Server: "s", Task: name, State: 2, Duration: d})
	}
	p := state.Processes["r"]
	srv := p.Servers["s"]

	if got := sortedTasks(p, srv)[0].Name; got != "fast" {
		t.Errorf("while running the first task = %s, want plan order (fast)", got)
	}
	state.Apply(store.Event{Type: "process_finished", GorunUUID: "r"})
	var names []string
	for _, task := range sortedTasks(p, srv) {
		names = append(names, task.Name)
	}
	if strings.Join(names, ",") != "slow,mid,fast" {
		t.Errorf("finished order = %v, want slow,mid,fast", names)
	}
}

func TestDashboardShowsCopyProgress(t *testing.T) {
	var state DashboardState
	state.Apply(store.Event{Type: "process_started", GorunUUID: "run-3", Title: "demo"})
	state.Apply(store.Event{Type: "plan", GorunUUID: "run-3", Server: "web-1", Tasks: []string{"upload"}})
	state.Apply(store.Event{Type: "task", GorunUUID: "run-3", Server: "web-1", Task: "upload", State: 1})
	state.Apply(store.Event{
		Type: "copy_progress", GorunUUID: "run-3", Server: "web-1", Task: "upload",
		File: "/srv/app/release.tar.gz", Bytes: 440 << 20, Total: 1 << 30, Percent: 42.97, BytesPerSecond: 12 << 20,
	})

	var buf bytes.Buffer
	if err := Dashboard(state).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	for _, want := range []string{"↑ release.tar.gz", "440.0 MB / 1.0 GB · 12.0 MB/s", `aria-valuenow="42"`, "width: 43.0%", "↑ release.tar.gz 42% · 0/1 tasks"} {
		if !strings.Contains(html, want) {
			t.Errorf("dashboard does not show %q", want)
		}
	}

	state.Apply(store.Event{Type: "task", GorunUUID: "run-3", Server: "web-1", Task: "upload", State: 2})
	if state.Processes["run-3"].Servers["web-1"].Tasks["upload"].Copy != nil {
		t.Error("a finished task still shows its copy")
	}
}

// A live task shows its check and verify: from the plan before they run, which one is
// running, and their command and output once they have.
func TestDashboardShowsCheckAndVerify(t *testing.T) {
	var state DashboardState
	state.Apply(store.Event{Type: "process_started", GorunUUID: "run-1", Title: "demo"})
	state.Apply(store.Event{Type: "plan", GorunUUID: "run-1", Server: "web-1", Tasks: []string{"install"},
		TaskMeta: []store.TaskMeta{{Name: "install", Check: "dpkg -s nginx", Verify: "nginx -v"}}})
	render := func() string {
		var buf bytes.Buffer
		if err := Dashboard(state).Render(context.Background(), &buf); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if html := render(); !strings.Contains(html, "$ dpkg -s nginx") || !strings.Contains(html, "$ nginx -v") {
		t.Errorf("planned check and verify missing:\n%s", html)
	}
	state.Apply(store.Event{Type: "task", GorunUUID: "run-1", Server: "web-1", Task: "install", State: store.StateRunning, Phase: "check", Command: "dpkg -s nginx"})
	if html := render(); !strings.Contains(html, "checking…") {
		t.Errorf("running check not marked")
	}
	if task := state.Processes["run-1"].Servers["web-1"].Tasks["install"]; task.Command != "" {
		t.Errorf("a running check's command shown as the task's: %q", task.Command)
	}
	state.Apply(store.Event{Type: "task", GorunUUID: "run-1", Server: "web-1", Task: "install", State: store.StateDone,
		Command: "apt-get install -y nginx",
		Check:   &store.Step{Command: "dpkg -s nginx", ExitCode: 1, Stderr: "not installed"},
		Verify:  &store.Step{Command: "nginx -v", Stdout: "nginx/1.24"}})
	html := render()
	for _, want := range []string{"Check command", "not installed", "Verify command", "nginx/1.24", "apt-get install -y nginx"} {
		if !strings.Contains(html, want) {
			t.Errorf("%q missing after the run", want)
		}
	}
}

// A live task lists the files it copies, from the plan.
func TestDashboardShowsCopies(t *testing.T) {
	var state DashboardState
	state.Apply(store.Event{Type: "process_started", GorunUUID: "run-1", Title: "demo"})
	state.Apply(store.Event{Type: "plan", GorunUUID: "run-1", Server: "web-1", Tasks: []string{"compose-up"},
		TaskMeta: []store.TaskMeta{{Name: "compose-up", Copies: []string{"scripts/stack-ok.sh → /home/ubuntu/stack-ok.sh"}}}})
	var buf bytes.Buffer
	if err := Dashboard(state).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if html := buf.String(); !strings.Contains(html, "scripts/stack-ok.sh → /home/ubuntu/stack-ok.sh") || !strings.Contains(html, ">Copies<") {
		t.Errorf("copies missing from the live task:\n%s", html)
	}
}

// TestDashboardShowsTheNewestRunFirst makes sure Live orders runs as History does: newest first,
// by start time, whatever order their events arrived in.
func TestDashboardShowsTheNewestRunFirst(t *testing.T) {
	var state DashboardState
	state.Apply(store.Event{Type: "process_started", GorunUUID: "late", Title: "Started second", StartedAt: "2026-11-27T10:00:05Z"})
	state.Apply(store.Event{Type: "process_started", GorunUUID: "early", Title: "Started first", StartedAt: "2026-11-27T10:00:01Z"})
	state.Apply(store.Event{Type: "task", GorunUUID: "missed-a", Server: "web-1", Task: "a"}) // its start was missed
	state.Apply(store.Event{Type: "task", GorunUUID: "missed-b", Server: "web-1", Task: "b"})

	want := []string{"late", "early", "missed-b", "missed-a"}
	if got := state.Newest(); !slices.Equal(got, want) {
		t.Errorf("Newest() = %v, want %v", got, want)
	}

	var buf bytes.Buffer
	if err := Dashboard(state).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	if strings.Index(html, "Started second") > strings.Index(html, "Started first") {
		t.Error("the dashboard shows the older run first")
	}
}

func TestTaskBar(t *testing.T) {
	now := time.Now()
	running := &TaskInfo{Name: "a", State: store.StateRunning, Started: now.Add(-4 * time.Second)}
	usually := func(d time.Duration) *Expected { return &Expected{Tasks: map[string]time.Duration{"s/a": d}} }
	for _, tt := range []struct {
		name     string
		run      ProcessState
		srv      ServerInfo
		task     *TaskInfo
		expect   *Expected
		percent  int
		class    string
		unknown  bool
		estimate bool
	}{
		{name: "waiting", task: &TaskInfo{Name: "a"}},
		{name: "part way", task: running, expect: usually(10 * time.Second), percent: 40, class: "bg-accent-500", estimate: true},
		{name: "over its usual time", task: running, expect: usually(time.Second), percent: maxEstimate, class: "bg-accent-500", estimate: true},
		{name: "never timed", task: running, class: "bg-accent-500", unknown: true},
		{name: "done", task: &TaskInfo{Name: "a", State: store.StateDone}, percent: 100, class: "bg-emerald-500"},
		{name: "unchanged", task: &TaskInfo{Name: "a", State: store.StateUnchanged}, percent: 100, class: "bg-emerald-500"},
		{name: "failed", task: &TaskInfo{Name: "a", State: store.StateFailed}, percent: 100, class: "bg-red-500"},
		{name: "skipped", task: &TaskInfo{Name: "a", State: store.StateSkipped}, percent: 100, class: "bg-amber-400"},
		{name: "run ended first", run: ProcessState{Finished: true}, task: running, expect: usually(10 * time.Second)},
		{name: "server failed", srv: ServerInfo{Error: "refused"}, task: &TaskInfo{Name: "a"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.srv.Name = "s"
			b := barFor(&tt.run, &tt.srv, tt.task, tt.expect, now)
			if b.Percent != tt.percent || b.Class != tt.class || b.Unknown != tt.unknown || (b.Since != "") != tt.estimate {
				t.Errorf("bar = %+v", b)
			}
		})
	}
}

func TestDashboardShowsABarPerServerAndTask(t *testing.T) {
	var state DashboardState
	state.Apply(store.Event{Type: "process_started", GorunUUID: "r", Title: "demo"})
	for _, srv := range []string{"web-1", "web-2"} {
		state.Apply(store.Event{Type: "plan", GorunUUID: "r", Server: srv, Tasks: []string{"a", "b"}})
	}
	state.Apply(store.Event{Type: "task", GorunUUID: "r", Server: "web-1", Task: "a", State: store.StateDone})
	state.Apply(store.Event{Type: "task", GorunUUID: "r", Server: "web-1", Task: "b", State: store.StateRunning})
	render := func() string {
		var buf bytes.Buffer
		if err := Dashboard(state).Render(context.Background(), &buf); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	html := render()
	for _, want := range []string{
		`aria-label="Tasks done on web-1" aria-valuemin="0" aria-valuemax="100" aria-valuenow="50"`,
		`aria-label="Tasks done on web-2" aria-valuemin="0" aria-valuemax="100" aria-valuenow="0"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("dashboard does not contain %q", want)
		}
	}
	if n := strings.Count(html, `aria-label="Progress of `); n != 4 {
		t.Errorf("%d task bars, want 4", n)
	}

	// an upload has a bar of its own, so the task doesn't show two
	state.Apply(store.Event{Type: "copy_progress", GorunUUID: "r", Server: "web-1", Task: "b", File: "/tmp/x", Bytes: 1, Total: 2, Percent: 50})
	if strings.Count(render(), `aria-label="Progress of b"`) != 1 {
		t.Error("only web-2's b should have a task bar while web-1's b uploads")
	}
}

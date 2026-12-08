package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestApplyRecordsPlannedTasksAndServerErrors(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "gorun.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()

	st.Apply(ctx, &Event{Type: "process_started", GorunUUID: "r1", Title: "demo", Servers: []string{"web-1"}})
	st.Apply(ctx, &Event{Type: "plan", GorunUUID: "r1", Server: "web-1", Address: "10.0.0.1", Tasks: []string{"a", "b"}})
	st.Apply(ctx, &Event{Type: "server_error", GorunUUID: "r1", Server: "web-1", Error: "connection refused"})
	st.Apply(ctx, &Event{Type: "process_finished", GorunUUID: "r1", Failed: 2})

	run, err := st.GetRun(ctx, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got := run.ServerErrors["web-1"]; got != "connection refused" {
		t.Errorf("server error = %q, want the reason stored", got)
	}
	if len(run.Tasks) != 2 {
		t.Fatalf("tasks = %d, want the 2 planned tasks recorded", len(run.Tasks))
	}

	// A task that already ran must not be reset by a replayed plan.
	st.Apply(ctx, &Event{Type: "task", GorunUUID: "r1", Server: "web-1", Task: "a", State: 2, Stdout: "ok"})
	st.Apply(ctx, &Event{Type: "plan", GorunUUID: "r1", Server: "web-1", Tasks: []string{"a"}})
	a, err := st.GetTask(ctx, "r1", "web-1", "a")
	if err != nil || a.State != 2 || a.Stdout != "ok" {
		t.Errorf("task a = %+v, %v; want it left as it ran", a, err)
	}
}

func TestApplyKeepsCheckAndVerify(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "gorun.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()
	st.Apply(ctx, &Event{Type: "process_started", GorunUUID: "r1"})
	st.Apply(ctx, &Event{Type: "plan", GorunUUID: "r1", Server: "web-1", Tasks: []string{"deploy"}})
	st.Apply(ctx, &Event{Type: "task", GorunUUID: "r1", Server: "web-1", Task: "deploy", State: StateUnchanged,
		Check: &Step{Command: "test -f /etc/app", ExitCode: 0, Stdout: "present"}})

	task, err := st.GetTask(ctx, "r1", "web-1", "deploy")
	if err != nil {
		t.Fatal(err)
	}
	if task.State != StateUnchanged || task.Check == nil || task.Check.Stdout != "present" || task.Verify != nil {
		t.Errorf("task = %+v, check = %+v; want unchanged with the check kept", task, task.Check)
	}
}

// A run keeps who started it and where; runs saved before that have no origin.
func TestApplyKeepsTheRunsOrigin(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "gorun.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()
	o := &Origin{User: "jen", Hostname: "laptop", Trigger: "cli", Command: []string{"gorun", "-r"},
		Git: &GitInfo{Commit: "abc", Dirty: true}, Labels: map[string]string{"ticket": "CHG-42"}}
	st.Apply(ctx, &Event{Type: "process_started", GorunUUID: "r1", Origin: o})
	st.Apply(ctx, &Event{Type: "process_started", GorunUUID: "r2"})

	run, err := st.GetRun(ctx, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if run.Origin == nil || run.Origin.Where() != "jen@laptop" || !run.Origin.Git.Dirty || run.Origin.Labels["ticket"] != "CHG-42" {
		t.Errorf("origin = %+v", run.Origin)
	}
	runs, err := st.ListRuns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range runs {
		if (r.ID == "r1") != (r.Origin != nil) {
			t.Errorf("run %s origin = %+v", r.ID, r.Origin)
		}
	}
}

// Each event a run sends is noted, so a run whose program stopped without finishing it can be
// told from one still going.
func TestApplyNotesWhenARunLastSentAnEvent(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "gorun.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()

	old := time.Now().Add(-2 * QuietAfter)
	st.Apply(ctx, &Event{Type: "process_started", GorunUUID: "r1", Title: "demo", StartedAt: old.Format(time.RFC3339Nano)})
	run, _ := st.GetRun(ctx, "r1")
	if run.LastEventAt.IsZero() || run.Quiet(time.Now()) {
		t.Fatalf("last event %v, quiet %v: want it noted now and the run not quiet", run.LastEventAt, run.Quiet(time.Now()))
	}
	if !run.Quiet(time.Now().Add(2 * QuietAfter)) {
		t.Errorf("a run with no event for twice QuietAfter isn't quiet")
	}
	st.Apply(ctx, &Event{Type: "process_finished", GorunUUID: "r1"})
	if run, _ = st.GetRun(ctx, "r1"); run.Quiet(time.Now().Add(2 * QuietAfter)) {
		t.Errorf("a finished run counts as quiet")
	}
}

func TestMarkRunStopped(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "gorun.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()

	start := time.Now().Add(-3 * time.Hour)
	st.Apply(ctx, &Event{Type: "process_started", GorunUUID: "r1", Title: "demo", StartedAt: start.Format(time.RFC3339Nano)})
	if ok, err := st.MarkRunStopped(ctx, "missing", "", time.Now()); ok || err != nil {
		t.Errorf("marking an unknown run = %v, %v; want false, nil", ok, err)
	}
	ok, err := st.MarkRunStopped(ctx, "r1", "jenda", time.Now())
	if !ok || err != nil {
		t.Fatalf("MarkRunStopped = %v, %v", ok, err)
	}
	run, _ := st.GetRun(ctx, "r1")
	if !run.Finished || run.Success || run.MarkedStoppedAt.IsZero() || run.MarkedStoppedBy != "jenda" ||
		!run.FinishedAt.Equal(run.LastEventAt) || run.Duration < 2*time.Hour {
		t.Errorf("marked run = %+v: want it finished, failed and marked, ending at its last event", run.RunSummary)
	}
	if ok, _ := st.MarkRunStopped(ctx, "r1", "", time.Now()); ok {
		t.Errorf("a run marked stopped could be marked again")
	}

	// a run that was only slow and finishes after all keeps its real result
	st.Apply(ctx, &Event{Type: "process_finished", GorunUUID: "r1", Success: true, FinishedAt: time.Now().Format(time.RFC3339Nano)})
	if run, _ = st.GetRun(ctx, "r1"); !run.Success || !run.MarkedStoppedAt.IsZero() || run.MarkedStoppedBy != "" {
		t.Errorf("after it finished: %+v, want the mark cleared", run.RunSummary)
	}
}

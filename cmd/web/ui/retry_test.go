package ui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun/internal/store"
)

// failedRun is a finished run whose step c failed on web-1, which d needed, and which passed on web-2.
func failedRun() *DashboardState {
	s := &DashboardState{Gorunfile: "/g"}
	s.Apply(store.Event{Type: "process_started", GorunUUID: "r", StartedAt: "2026-12-31T10:00:00Z", Origin: &store.Origin{Gorunfile: "/g"}})
	for _, srv := range []string{"web-1", "web-2"} {
		s.Apply(store.Event{Type: "plan", GorunUUID: "r", Server: srv, Tasks: []string{"a", "b", "c", "d"}})
		for _, n := range []string{"a", "b", "c", "d"} {
			ev := store.Event{Type: "task", GorunUUID: "r", Server: srv, Task: n, State: store.StateDone, Duration: 1}
			if srv == "web-1" && n == "c" {
				ev.State, ev.ExitCode, ev.Stderr = store.StateFailed, 1, "cp: error writing 'index.html': No space left on device"
			}
			if srv == "web-1" && n == "d" {
				ev.State, ev.Error = store.StateSkipped, "dependent task (c) failed, aborting task (d)"
			}
			s.Apply(ev)
		}
	}
	s.Apply(store.Event{Type: "process_finished", GorunUUID: "r", Failed: 1, Duration: int64(time.Minute)})
	return s
}

func draw(t *testing.T, s *DashboardState, v Viewer) string {
	t.Helper()
	var b strings.Builder
	if err := Dashboard(*s).Render(WithViewer(context.Background(), v), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestAFailedStepShowsItsFixAndTriesAgain(t *testing.T) {
	s := failedRun()
	page := draw(t, s, Viewer{})
	for _, want := range []string{"What went wrong", "No space left on device", "Likely fix", "The disk is full", "Try again from here",
		"/run/retry?run=r&amp;server=web-1", "Runs this step and the one after it", "Not run, because it needs step 3"} {
		if !strings.Contains(page, want) {
			t.Errorf("the failed step lacks %q", want)
		}
	}
	if page := draw(t, s, Viewer{LoginOn: true}); strings.Contains(page, "/run/retry") || !strings.Contains(page, "Try again from here") {
		t.Error("signed out, the button should show but not work")
	}
	s.Gorunfile = "/other"
	if page := draw(t, s, Viewer{}); strings.Contains(page, "/run/retry") || !strings.Contains(page, "open the Gorunfile it used first") {
		t.Error("another Gorunfile's steps can't be tried again")
	}
}

func TestARetryMovesTheSameSteps(t *testing.T) {
	s := failedRun()
	if todo, done := s.Unfinished("r", "web-1"); !slices.Equal(todo, []string{"c", "d"}) || !slices.Equal(done, []string{"a", "b"}) {
		t.Fatalf("todo %v, done %v", todo, done)
	}
	if !s.StartRetry("r", "web-1", "r2") || s.StartRetry("r", "web-1", "r3") {
		t.Fatal("a retry should start once")
	}
	p := s.Processes["r"]
	srv := p.Servers["web-1"]
	if p.Finished || serverHasFailed(srv) || srv.Tasks["a"].State != store.StateDone || srv.Tasks["c"].State != store.StatePending {
		t.Fatalf("after starting: %+v", srv)
	}
	if !slices.Equal(s.RunsOf("r"), []string{"r", "r2"}) {
		t.Errorf("runs = %v", s.RunsOf("r"))
	}
	if !strings.Contains(draw(t, s, Viewer{}), `data-key="r/web-1/r2" data-open open`) {
		t.Error("the server should stay open while it is tried again")
	}

	s.Apply(store.Event{Type: "process_started", GorunUUID: "r2"})
	s.Apply(store.Event{Type: "plan", GorunUUID: "r2", Server: "web-1", Tasks: []string{"c", "new", "d"}}) // d needs a new step now
	s.Apply(store.Event{Type: "task", GorunUUID: "r2", Server: "web-1", Task: "c", State: store.StateFailed})
	s.Apply(store.Event{Type: "process_finished", GorunUUID: "r2", Failed: 1})
	if !p.Finished || p.Success || len(s.Processes) != 1 || !slices.Equal(srv.Order, []string{"a", "b", "c", "new", "d"}) {
		t.Fatalf("after failing again: finished %v, passed %v, %d cards, steps %v", p.Finished, p.Success, len(s.Processes), srv.Order)
	}

	if !s.StartRetry("r", "web-1", "r3") {
		t.Fatal("it should try again after failing again")
	}
	for _, n := range []string{"c", "new", "d"} {
		s.Apply(store.Event{Type: "task", GorunUUID: "r3", Server: "web-1", Task: n, State: store.StateDone})
	}
	s.Apply(store.Event{Type: "process_finished", GorunUUID: "r3", Success: true})
	if !p.Finished || !p.Success || time.Duration(p.Duration) > 2*time.Minute {
		t.Errorf("after passing: finished %v, passed %v, took %s", p.Finished, p.Success, time.Duration(p.Duration))
	}
	if page := draw(t, s, Viewer{}); !strings.Contains(page, "/history/r3") || strings.Contains(page, "What went wrong") {
		t.Error("the card should link to the last try and show no failure")
	}
	s.ClearFinished()
	if len(s.Processes) != 0 || len(s.retries) != 0 {
		t.Error("clearing left something behind")
	}
}

func TestARetryThatCannotStartPutsTheStepsBack(t *testing.T) {
	s := failedRun()
	s.StartRetry("r", "web-1", "r2")
	if !s.RetryNotStarted("r2", "no such secret") || s.RetryNotStarted("r", "") {
		t.Fatal("only a retry can be put back")
	}
	p := s.Processes["r"]
	if !p.Finished || p.Success || p.Servers["web-1"].Tasks["c"].State != store.StateFailed || !strings.Contains(draw(t, s, Viewer{}), "no such secret") {
		t.Error("the failed step should be back, with the reason")
	}
}

// One server can be tried again while the run goes on elsewhere, and the card is over when both are.
func TestARetryDuringTheRun(t *testing.T) {
	s := &DashboardState{}
	s.Apply(store.Event{Type: "process_started", GorunUUID: "r"})
	for _, srv := range []string{"bad", "slow"} {
		s.Apply(store.Event{Type: "plan", GorunUUID: "r", Server: srv, Tasks: []string{"a"}})
	}
	s.Apply(store.Event{Type: "task", GorunUUID: "r", Server: "slow", Task: "a", State: store.StateRunning})
	s.Apply(store.Event{Type: "server_error", GorunUUID: "r", Server: "bad", Error: "connection refused"})
	if !s.StartRetry("r", "bad", "r2") {
		t.Fatal("a server that failed can be tried again at once")
	}
	s.Apply(store.Event{Type: "task", GorunUUID: "r", Server: "slow", Task: "a", State: store.StateDone})
	s.Apply(store.Event{Type: "process_finished", GorunUUID: "r", Failed: 1})
	p := s.Processes["r"]
	if p.Finished {
		t.Error("the card is over while its retry is going")
	}
	s.Apply(store.Event{Type: "task", GorunUUID: "r2", Server: "bad", Task: "a", State: store.StateDone})
	s.Apply(store.Event{Type: "process_finished", GorunUUID: "r2", Success: true})
	if !p.Finished || !p.Success {
		t.Error("the card should have passed")
	}
}

func TestFixTextKeepsItsSpacing(t *testing.T) {
	var b strings.Builder
	if err := fixText("Run `df -h` (`du`), then again.").Render(t.Context(), &b); err != nil {
		t.Fatal(err)
	}
	if got := strings.ReplaceAll(b.String(), ` class="font-mono text-[0.9em]"`, ""); got != "Run <code>df -h</code> (<code>du</code>), then again." {
		t.Errorf("got %q", got)
	}
}

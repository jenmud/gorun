package websrv

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// While a run is going, /runs/active counts it and its tasks for the header's indicator, and its
// Live progress bar moves; a finished run counts for neither.
func TestRunningWorkShowsAnIndicator(t *testing.T) {
	a, _ := newStoredApp(t)
	tasks := map[string]*ui.TaskInfo{
		"a": {Name: "a", State: store.StateDone},
		"b": {Name: "b", State: store.StateRunning},
		"c": {Name: "c", State: store.StatePending},
	}
	a.mu.Lock()
	a.dash = ui.DashboardState{
		Processes: map[string]*ui.ProcessState{
			"run-1": {UUID: "run-1", ServerOrder: []string{"s"}, Servers: map[string]*ui.ServerInfo{"s": {Name: "s", Order: []string{"a", "b", "c"}, Tasks: tasks}}},
			"run-0": {UUID: "run-0", Finished: true, ServerOrder: []string{}, Servers: map[string]*ui.ServerInfo{}},
		},
		ProcessOrder: []string{"run-0", "run-1"},
	}
	a.mu.Unlock()

	var got activeRuns
	if err := json.Unmarshal(get(t, a, "/runs/active").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got != (activeRuns{Runs: 1, Done: 1, Total: 3}) {
		t.Errorf("/runs/active = %+v, want 1 run with 1 of 3 tasks done", got)
	}
	page := get(t, a, "/").Body.String()
	for _, want := range []string{`id="run-indicator"`, `class="gorun-working"`, "animate-pulse"} {
		if !strings.Contains(page, want) {
			t.Errorf("the Live page lacks %s", want)
		}
	}
}

package ui

import (
	"testing"
	"time"

	"github.com/jenmud/gorun/internal/store"
)

func TestStepStatusSaysHowLong(t *testing.T) {
	e := &Expected{Names: map[string]time.Duration{"known": 5 * time.Second}}
	srv := &ServerInfo{Name: "s"}
	for _, c := range []struct {
		run  ProcessState
		task TaskInfo
		want string
	}{
		{ProcessState{}, TaskInfo{Name: "known"}, "Usually 5.0s"},
		{ProcessState{}, TaskInfo{Name: "new"}, "Waiting"},
		{ProcessState{CheckOnly: true}, TaskInfo{Name: "known"}, "Waiting"},
		{ProcessState{Finished: true}, TaskInfo{Name: "known"}, "Not run"},
		{ProcessState{}, TaskInfo{Name: "known", State: store.StateDone, Duration: int64(4 * time.Second)}, "Took 4.0s, usually 5.0s"},
		{ProcessState{}, TaskInfo{Name: "new", State: store.StateDone, Duration: int64(4 * time.Second)}, "Took 4.0s"},
		{ProcessState{}, TaskInfo{Name: "known", State: store.StateFailed, Duration: int64(4 * time.Second)}, "Failed after 4.0s"},
		{ProcessState{}, TaskInfo{Name: "known", State: store.StateUnchanged, Duration: int64(45 * time.Millisecond)}, "Already done, checked in 45ms"},
		{ProcessState{CheckOnly: true}, TaskInfo{Name: "known", State: store.StateWouldRun, Duration: 300}, "Will run: it has no check to tell if it is already done, usually 5.0s"},
		{ProcessState{CheckOnly: true}, TaskInfo{Name: "known", CheckCmd: "test -f x", State: store.StateWouldRun}, "Will change, usually 5.0s"},
	} {
		if got := stepStatus(&c.run, srv, &c.task, e); got != c.want {
			t.Errorf("%s in state %d: got %q, want %q", c.task.Name, c.task.State, got, c.want)
		}
	}
}

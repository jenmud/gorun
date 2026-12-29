package websrv

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/jenmud/gorun/internal/store"
)

// timingOf saves a run of web-1 and web-2 from the task events and reads its timing back.
func timingOf(t *testing.T, tasks ...store.Event) runTiming {
	t.Helper()
	a, _ := newTestApp(t)
	ctx, at := context.Background(), time.Now().Add(-time.Hour)
	a.store.Apply(ctx, &store.Event{Type: "process_started", GorunUUID: "r1", StartedAt: at.Format(time.RFC3339Nano), Servers: []string{"web-1", "web-2"}})
	for _, ev := range tasks {
		ev.Type, ev.GorunUUID = "task", "r1"
		if ev.StartedAt != "" { // given as how far into the run
			in, err := time.ParseDuration(ev.StartedAt)
			if err != nil {
				t.Fatal(err)
			}
			ev.StartedAt = at.Add(in).Format(time.RFC3339Nano)
		}
		a.store.Apply(ctx, &ev)
	}
	a.store.Apply(ctx, &store.Event{Type: "process_finished", GorunUUID: "r1", Duration: int64(10 * time.Second)})
	var d runTiming
	if err := json.Unmarshal(get(t, a, "/history/r1/timing").Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Servers) != 2 || d.Took != 10_000 {
		t.Fatalf("timing = %+v, want both servers and 10s", d)
	}
	return d
}

func TestTimingShowsWhatRanWhen(t *testing.T) {
	d := timingOf(t,
		store.Event{Server: "web-1", Task: "a", State: store.StateDone, StartedAt: "1s", Duration: int64(2 * time.Second)},
		store.Event{Server: "web-2", Task: "b", State: store.StateFailed, StartedAt: "4s", Duration: int64(5 * time.Second)},
		store.Event{Server: "web-2", Task: "a", State: store.StateUnchanged, StartedAt: "1s", Duration: int64(3 * time.Second)},
		store.Event{Server: "web-2", Task: "c", State: store.StateSkipped})
	last := d.Servers[0]
	if d.Guessed || last.Name != "web-2" || len(last.Tasks) != 2 {
		t.Fatalf("timing = %+v, want web-2 first, without its skipped task", d)
	}
	if last.Tasks[0] != (taskSpan{"a", 1000, 3000, "unchanged"}) || last.Tasks[1] != (taskSpan{"b", 4000, 5000, "failed"}) {
		t.Errorf("web-2 = %+v", last.Tasks)
	}
}

func TestTimingOfARunWithoutStartTimes(t *testing.T) {
	d := timingOf(t,
		store.Event{Server: "web-1", Task: "a", State: store.StateDone, Duration: int64(2 * time.Second)},
		store.Event{Server: "web-1", Task: "b", State: store.StateDone, Duration: int64(3 * time.Second)})
	got := d.Servers[0].Tasks
	if !d.Guessed || len(got) != 2 || got[0].From != 0 || got[1].From != 2000 {
		t.Errorf("timing = %+v, want the tasks one after another", d)
	}
}

func TestTimingOfAnUnknownRun(t *testing.T) {
	a, _ := newTestApp(t)
	if rec := get(t, a, "/history/nope/timing"); rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

package websrv

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// expectedRuns is how many recent finished runs the live page's "usually takes" is drawn from.
const expectedRuns = 50

// refreshExpected works out from the history how long runs and tasks usually take, for the live
// page's estimates. It runs at startup and after each run finishes.
func (a *app) refreshExpected(ctx context.Context) {
	if a.store == nil {
		return
	}
	e, err := expectedFrom(ctx, a.store)
	if err != nil {
		slog.WarnContext(ctx, "live estimates", "error", err)
		return
	}
	a.mu.Lock()
	a.dash.Expect = e
	a.mu.Unlock()
}

// expectedFrom takes the median duration of each run title and task over the recent finished
// runs. Check-only runs and tasks that only ran their check are left out: they say nothing
// about how long the real work takes.
func expectedFrom(ctx context.Context, st *store.Store) (*ui.Expected, error) {
	runs, err := st.ListRuns(ctx) // oldest first
	if err != nil {
		return nil, err
	}
	byTitle := map[string][]time.Duration{}
	var ids []string
	for i := len(runs) - 1; i >= 0 && len(ids) < expectedRuns; i-- {
		r := runs[i]
		if !r.Finished || r.CheckOnly || !r.MarkedStoppedAt.IsZero() {
			continue
		}
		ids = append(ids, r.ID)
		if r.Origin == nil || r.Origin.Labels[retryOfLabel] == "" { // a retry does only the end of a run
			byTitle[r.Title] = append(byTitle[r.Title], r.Duration)
		}
	}
	tasks, _, err := st.RunRows(ctx, ids)
	if err != nil {
		return nil, err
	}
	byTask, byName := map[string][]time.Duration{}, map[string][]time.Duration{}
	for _, t := range tasks {
		if t.State != store.StateDone || t.Duration <= 0 {
			continue
		}
		byTask[t.Server+"/"+t.Name] = append(byTask[t.Server+"/"+t.Name], t.Duration)
		byName[t.Name] = append(byName[t.Name], t.Duration)
	}
	return &ui.Expected{Runs: medians(byTitle), Tasks: medians(byTask), Names: medians(byName)}, nil
}

func medians(m map[string][]time.Duration) map[string]time.Duration {
	out := make(map[string]time.Duration, len(m))
	for k, ds := range m {
		slices.Sort(ds)
		out[k] = ds[len(ds)/2]
	}
	return out
}

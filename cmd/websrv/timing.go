package websrv

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/jenmud/gorun/internal/store"
)

// runTiming is what ran when in one run, for the chart the timeline shows. Times are in
// milliseconds, a task's start counted from the start of the run.
type runTiming struct {
	Took int64 `json:"took"`
	// Guessed is set when a task's start wasn't saved, as in runs from before gorun kept it. The
	// tasks are then drawn one after another, in the order they were planned.
	Guessed bool          `json:"guessed,omitempty"`
	Servers []serverSpans `json:"servers"` // the one that finished last first
}

// serverSpans is one server's part of a run.
type serverSpans struct {
	Name  string     `json:"name"`
	Error string     `json:"error,omitempty"` // why it couldn't run anything
	Tasks []taskSpan `json:"tasks"`           // in the order they started
}

func (s serverSpans) end() int64 {
	end := int64(0)
	for _, t := range s.Tasks {
		end = max(end, t.From+t.Took)
	}
	return end
}

// taskSpan is the time one task took.
type taskSpan struct {
	Name  string `json:"name"`
	From  int64  `json:"from"`
	Took  int64  `json:"took"`
	State string `json:"state"` // passed, unchanged, failed, running or stopped
}

// timingHandler answers with what ran when in a saved run.
func (a *app) timingHandler(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		http.NotFound(w, r)
		return
	}
	run, err := a.store.GetRun(r.Context(), r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "run timing", "error", err)
		http.Error(w, "could not read the run: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(timing(run, time.Now()))
}

// timing works out what ran when in run. Tasks that never started are left out.
func timing(run *store.RunDetail, now time.Time) runTiming {
	state := runState(run.RunSummary, now)
	d := runTiming{Took: runTook(run.RunSummary, state, now), Servers: []serverSpans{}}
	// a run is drawn all one way: real starts beside guessed ones would look like they compare
	d.Guessed = slices.ContainsFunc(run.Tasks, func(t store.TaskDetail) bool { return taskRan(t) && t.StartedAt.IsZero() })
	for _, name := range run.Servers {
		s := serverSpans{Name: name, Error: run.ServerErrors[name], Tasks: []taskSpan{}}
		next := int64(0)
		for _, t := range run.Tasks {
			if t.Server != name || !taskRan(t) {
				continue
			}
			span := taskSpan{Name: t.Name, From: next, Took: t.Duration.Milliseconds(), State: "passed"}
			if !d.Guessed {
				span.From = max(0, t.StartedAt.Sub(run.StartedAt).Milliseconds())
			}
			switch t.State {
			case store.StateFailed:
				span.State = "failed"
			case store.StateUnchanged, store.StateWouldRun:
				span.State = "unchanged"
			case store.StateRunning: // no duration yet: until now, or until the run went quiet
				span.State = state
				span.Took = max(0, d.Took-span.From)
				if state != "running" {
					span.State = "stopped"
				}
			}
			next = span.From + span.Took
			s.Tasks = append(s.Tasks, span)
		}
		slices.SortStableFunc(s.Tasks, func(x, y taskSpan) int { return cmp.Compare(x.From, y.From) })
		d.Took = max(d.Took, s.end())
		d.Servers = append(d.Servers, s)
	}
	slices.SortStableFunc(d.Servers, func(x, y serverSpans) int { return cmp.Compare(y.end(), x.end()) })
	return d
}

// taskRan reports whether the task started.
func taskRan(t store.TaskDetail) bool {
	return t.State != store.StatePending && t.State != store.StateSkipped
}

// runTook is how long a run took, in milliseconds: so far for one still going, and until it was
// last heard from for one that stopped.
func runTook(s store.RunSummary, state string, now time.Time) int64 {
	switch {
	case s.Finished:
		return s.Duration.Milliseconds()
	case state == "running":
		return max(0, now.Sub(s.StartedAt).Milliseconds())
	case !s.LastEventAt.IsZero():
		return max(0, s.LastEventAt.Sub(s.StartedAt).Milliseconds())
	}
	return 0
}

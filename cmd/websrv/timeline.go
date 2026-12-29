package websrv

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/jenmud/gorun"
)

// The timeline shows each schedule's next few runs, no further ahead than comingWithin.
const (
	comingEach   = 3
	comingWithin = 7 * 24 * time.Hour
)

// timelineData is what History's timeline draws. Times are in milliseconds since 1970.
type timelineData struct {
	Now    int64       `json:"now"`
	Runs   []timedRun  `json:"runs"`   // oldest first
	Coming []comingRun `json:"coming"` // soonest first
}

// timedRun is one saved run on the timeline.
type timedRun struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	At       int64  `json:"at"`
	Took     int64  `json:"took"` // milliseconds; 0 for a run still going
	State    string `json:"state"`
	Who      string `json:"who"`
	Schedule string `json:"schedule,omitempty"`
	Servers  int    `json:"servers"`
	Tasks    int    `json:"tasks"`
	Failed   int    `json:"failed"`
}

// comingRun is a time a schedule is due to run.
type comingRun struct {
	Schedule string `json:"schedule"`
	Target   string `json:"target"`
	At       int64  `json:"at"`
}

// timelineHandler answers History's timeline with every saved run, and what is scheduled next.
func (a *app) timelineHandler(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	d := timelineData{Now: now.UnixMilli(), Runs: []timedRun{}, Coming: []comingRun{}}
	if a.store != nil {
		runs, err := a.runList(r.Context())
		if err != nil {
			slog.ErrorContext(r.Context(), "timeline", "error", err)
			http.Error(w, "could not read the history: "+err.Error(), http.StatusInternalServerError)
			return
		}
		for _, s := range slices.Backward(runs) {
			t := timedRun{ID: s.ID, Title: s.Title, At: s.StartedAt.UnixMilli(), State: runState(s, now), Schedule: s.Schedule,
				Servers: s.Servers, Tasks: s.TotalTasks, Failed: s.Failed}
			if who := runWho(s); who != "unknown" {
				t.Who = who
			}
			switch {
			case s.Finished:
				t.Took = s.Duration.Milliseconds()
			case t.State == "stopped" && !s.LastEventAt.IsZero(): // as long as it was heard from
				t.Took = max(0, s.LastEventAt.Sub(s.StartedAt).Milliseconds())
			}
			d.Runs = append(d.Runs, t)
		}
	}
	a.mu.Lock()
	cfg, sched := a.cfg, a.sched
	a.mu.Unlock()
	if cfg != nil && sched != nil { // without a scheduler here nothing will fire
		d.Coming = comingRuns(cfg.Schedules, sched.Status(), now)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(d)
}

// comingRuns works out when the schedules run next, leaving out paused ones and skipped runs.
func comingRuns(schedules []gorun.Schedule, status []gorun.ScheduleStatus, now time.Time) []comingRun {
	out := []comingRun{}
	for _, sc := range schedules {
		i := slices.IndexFunc(status, func(st gorun.ScheduleStatus) bool { return st.Name == sc.Name })
		if i < 0 || status[i].Paused || status[i].Next.IsZero() {
			continue
		}
		at, ok, err := status[i].Next, true, error(nil)
		if status[i].SkipNext {
			at, ok, err = sc.Next(at)
		}
		for n := 0; n < comingEach && ok && err == nil && at.Sub(now) <= comingWithin; n++ {
			out = append(out, comingRun{Schedule: sc.Name, Target: sc.Target, At: at.UnixMilli()})
			at, ok, err = sc.Next(at)
		}
	}
	slices.SortStableFunc(out, func(x, y comingRun) int { return int(x.At - y.At) })
	return out
}

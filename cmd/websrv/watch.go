package websrv

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// The daily check of watched bundles: a check-only run of the tasks of every bundle with watch set, on the
// servers that list them. Live shows what the last one found in a line, and the webhooks are told
// when a server newly needs a change.

const (
	watchHour    = 7 // when the check is due, in this machine's time zone
	watchTrigger = "watch"
	watchTitle   = "Daily check"
)

// watch is the daily check of one Gorunfile.
type watch struct {
	path      string // as gorun loads it
	bundles   []string
	titles    map[string]string // task descriptions, which the history doesn't keep
	noServers bool
	err       string

	restored      bool      // the last check was looked up in the history
	checked       []string  // the bundles the last check covered
	at            time.Time // when it started
	again         bool      // look again now: something ran since
	running, last string    // run ids
}

func isWatchRun(o *store.Origin) bool { return o != nil && o.Trigger == watchTrigger }

// watchSlot is when the latest daily check was due.
func watchSlot(now time.Time) time.Time {
	due := time.Date(now.Year(), now.Month(), now.Day(), watchHour, 0, 0, 0, now.Location())
	if due.After(now) {
		due = time.Date(now.Year(), now.Month(), now.Day()-1, watchHour, 0, 0, 0, now.Location())
	}
	return due
}

// due reports whether w should be checked: once a day, and at once when what it watches changed or
// a run may have put things right.
func (w *watch) due(now time.Time) bool {
	going := w.running != "" && now.Sub(w.at) < 12*time.Hour // else its end was never heard
	return !w.noServers && !going &&
		(w.again || w.at.Before(watchSlot(now)) || !slices.Equal(w.checked, w.bundles))
}

// setWatch notes which bundles of cfg, just loaded, are watched.
func (a *app) setWatch(cfg *gorun.Config) {
	bundles := cfg.WatchedBundles()
	if !a.keepsStored {
		a.dropWatches(func(w *watch) bool { return w.path != cfg.Path })
	}
	if len(bundles) == 0 {
		a.dropWatches(func(w *watch) bool { return w.path == cfg.Path })
		return
	}
	servers, err := cfg.WatchedServers()
	a.mu.Lock()
	i := slices.IndexFunc(a.watches, func(w *watch) bool { return w.path == cfg.Path })
	if i < 0 {
		i = len(a.watches)
		a.watches = append(a.watches, &watch{path: cfg.Path})
	}
	w := a.watches[i]
	w.bundles, w.noServers, w.err = bundles, err == nil && len(servers) == 0, ""
	w.titles = map[string]string{}
	for name, t := range cfg.Tasks {
		w.titles[name] = t.Description
	}
	a.showWatches()
	a.mu.Unlock()
	a.pushDashboard()
	a.wakeWatch()
}

// dropWatches forgets the watches gone picks, and takes their checks off Live.
func (a *app) dropWatches(gone func(*watch) bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.watches = slices.DeleteFunc(a.watches, func(w *watch) bool {
		if !gone(w) {
			return false
		}
		if cancel := a.runs[w.running]; cancel != nil {
			cancel()
		}
		a.dash.Remove(w.running)
		a.dash.Remove(w.last)
		return true
	})
	a.showWatches()
}

// showWatches puts the watches on the dashboard. Callers hold a.mu.
func (a *app) showWatches() {
	a.dash.Watches = nil
	for _, w := range a.watches {
		open := w.path == a.cfgPath
		if w.noServers && !open {
			continue // such as a library Gorunfile the others include
		}
		v := ui.Watch{Path: originPath(w.path), Bundles: w.bundles, Open: open, NoServers: w.noServers, Running: w.running, Last: w.last, Error: w.err}
		if len(a.watches) > 1 {
			v.Name = a.storedNameOf(w.path)
		}
		a.dash.Watches = append(a.dash.Watches, v)
	}
}

// isWatchedRun reports whether id is a daily check on Live. Callers hold a.mu.
func (a *app) isWatchedRun(id string) bool {
	return slices.ContainsFunc(a.watches, func(w *watch) bool { return w.last == id })
}

func (a *app) wakeWatch() {
	select {
	case a.watchNow <- struct{}{}:
	default: // awake already, or not started
	}
}

// watchLoop runs the checks that are due, until ctx is done. It looks each minute, so a machine
// that slept through the hour catches up.
func (a *app) watchLoop(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		a.watchTick(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-a.watchNow:
		}
	}
}

// watchTick starts every check due at now, unless a run is changing its servers.
func (a *app) watchTick(ctx context.Context, now time.Time) {
	a.mu.Lock()
	watches := slices.Clone(a.watches)
	a.mu.Unlock()
	for _, w := range watches {
		a.restoreWatch(ctx, w)
		a.mu.Lock()
		start := w.due(now) && !a.dash.Busy(originPath(w.path))
		if start {
			w.at, w.checked, w.again = now, w.bundles, false
		}
		a.mu.Unlock()
		if start {
			a.startWatch(w)
		}
	}
}

// startWatch loads w's Gorunfile as it is now and starts its check in the background.
func (a *app) startWatch(w *watch) {
	cfg := a.newConfig()
	err := cfg.LoadFile(w.path)
	var servers []gorun.Server
	if err == nil {
		cfg.ResolvePaths(filepath.Dir(cfg.Path))
		servers, err = cfg.WatchedServers()
	}
	if err != nil {
		slog.Error("the daily check didn't start", "gorunfile", w.path, "error", err)
	}
	a.mu.Lock()
	w.err, w.noServers = "", err == nil && len(servers) == 0
	if err != nil {
		w.err = err.Error()
	}
	if err == nil && len(servers) > 0 && slices.Contains(a.watches, w) {
		w.running = newRunID(watchTrigger)
		cfg.GorunUUID = w.running
	}
	id := w.running
	a.showWatches()
	a.mu.Unlock()
	if id == "" {
		a.pushDashboard()
		return
	}
	cfg.Title, cfg.CheckOnly = watchTitle, true
	cfg.Origin = gorun.Origin{Version: Version, Trigger: watchTrigger, Labels: map[string]string{watchTrigger: strings.Join(w.checked, ",")}}
	if a.nc == nil {
		cfg.Recorder = a
	}
	a.start(cfg, servers, func(err error) { a.watchEnded(w, id, err) })
}

// watchEnded frees w for its next check when the run id ended with err before it could report
// anything, as when a template doesn't fill in: such a run sends no event.
func (a *app) watchEnded(w *watch, id string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil && w.running == id && a.dash.Processes[id] == nil {
		w.running, w.err = "", err.Error()
		a.showWatches()
		go a.pushDashboard()
	}
}

// watchFinished takes note of a run that ended: a daily check's result replaces the last one, and
// tells the webhooks when a server newly needs a change; any other run may have put things right.
func (a *app) watchFinished(ev store.Event) {
	a.mu.Lock()
	p := a.dash.Card(ev.GorunUUID)
	for _, w := range a.watches {
		if w.running != ev.GorunUUID {
			last, ok := a.dash.WatchResult(w.last)
			if ok && p != nil && !p.CheckOnly && p.Origin != nil && p.Origin.Gorunfile == originPath(w.path) && len(last.Outdated)+len(last.Failed) > 0 {
				w.again = true
				defer a.wakeWatch()
			}
			continue
		}
		before, _ := a.dash.WatchResult(w.last)
		now, _ := a.dash.WatchResult(w.running)
		a.dash.Remove(w.last)
		w.last, w.running = w.running, ""
		a.showWatches()
		if newlyOutdated(before, now) {
			start := store.Event{GorunUUID: p.UUID, Title: p.Title, Servers: p.ServerOrder, StartedAt: p.StartedAt, CheckOnly: true, Origin: p.Origin}
			run := summarize(start, ev, nil)
			run.Outdated, run.note = now.Outdated, joinSentences(now.Rest(), now.Unreached(), now.Unchecked())
			a.deliverAll(notifyOutdated, nil, run)
		}
	}
	a.mu.Unlock()
}

// newlyOutdated reports whether now has a step to change that before didn't, so a server left as it
// is doesn't send the same message every day.
func newlyOutdated(before, now ui.WatchResult) bool {
	for _, o := range now.Outdated {
		i := slices.IndexFunc(before.Outdated, func(b ui.Outdated) bool { return b.Server == o.Server })
		for _, t := range o.Tasks {
			if i < 0 || !slices.Contains(before.Outdated[i].Tasks, t) {
				return true
			}
		}
	}
	return false
}

// Most servers and steps a message names, so a large fleet's still fits in a chat.
const (
	maxOutdatedServers = 10
	maxOutdatedSteps   = 5
)

// outdatedText says which servers need which changes.
func outdatedText(run hookRun) string {
	var parts []string
	for i, o := range run.Outdated {
		if i == maxOutdatedServers {
			parts = append(parts, fmt.Sprintf("and %d more to change", len(run.Outdated)-i))
			break
		}
		steps := o.Titles
		if len(steps) > maxOutdatedSteps {
			steps = append(slices.Clone(steps[:maxOutdatedSteps]), fmt.Sprintf("and %d more", len(steps)-maxOutdatedSteps))
		}
		parts = append(parts, fmt.Sprintf("%s needs %s (%s)", o.Server, plural(len(o.Tasks), "change"), strings.Join(steps, ", ")))
	}
	return strings.TrimSpace("gorun: " + strings.Join(parts, ", ") + ". " + run.note)
}

// joinSentences ends each text that isn't empty with a full stop and puts them on one line.
func joinSentences(texts ...string) string {
	out := ""
	for _, t := range texts {
		if t != "" {
			out += t + ". "
		}
	}
	return strings.TrimSpace(out)
}

// restoreWatch puts w's last finished check back on Live from the history, once, so a restart
// neither forgets what it found nor checks and tells about it again.
func (a *app) restoreWatch(ctx context.Context, w *watch) {
	a.mu.Lock()
	skip := w.restored || a.store == nil
	w.restored = true
	a.mu.Unlock()
	if skip {
		return
	}
	runs, err := a.store.ListRuns(ctx)
	if err != nil {
		slog.WarnContext(ctx, "read the last daily check", "error", err)
		return
	}
	path := originPath(w.path)
	for _, r := range slices.Backward(runs) {
		if !r.Finished || !isWatchRun(r.Origin) || r.Origin.Gorunfile != path {
			continue
		}
		d, err := a.store.GetRun(ctx, r.ID)
		if err != nil {
			slog.WarnContext(ctx, "read the last daily check", "error", err)
			return
		}
		a.mu.Lock()
		for _, ev := range savedEvents(d, w.titles) {
			a.dash.Apply(ev)
		}
		w.last, w.at = r.ID, r.StartedAt
		w.checked = strings.Split(r.Origin.Labels[watchTrigger], ",")
		a.showWatches()
		a.mu.Unlock()
		a.pushDashboard()
		return
	}
}

// savedEvents are the events that put the saved run d back on the dashboard, with the tasks'
// descriptions from titles.
func savedEvents(d *store.RunDetail, titles map[string]string) []store.Event {
	started := d.StartedAt.UTC().Format(time.RFC3339Nano)
	out := []store.Event{{Type: "process_started", GorunUUID: d.ID, Title: d.Title, Servers: d.Servers, StartedAt: started, CheckOnly: d.CheckOnly, Origin: d.Origin}}
	for _, name := range d.Servers {
		plan := store.Event{Type: "plan", GorunUUID: d.ID, Server: name, Address: d.ServerAddress[name]}
		var tasks []store.Event
		for _, t := range d.Tasks {
			if t.Server != name {
				continue
			}
			meta := store.TaskMeta{Name: t.Name, Description: titles[t.Name]}
			if t.Check != nil {
				meta.Check = t.Check.Command
			}
			plan.Tasks, plan.TaskMeta = append(plan.Tasks, t.Name), append(plan.TaskMeta, meta)
			tasks = append(tasks, store.Event{Type: "task", GorunUUID: d.ID, Server: name, Task: t.Name, State: t.State, ExitCode: t.ExitCode, Duration: int64(t.Duration), Check: t.Check, OS: t.OS, Variant: t.Variant})
		}
		out = append(append(out, plan), tasks...)
		if e := d.ServerErrors[name]; e != "" {
			out = append(out, store.Event{Type: "server_error", GorunUUID: d.ID, Server: name, Error: e})
		}
	}
	return append(out, store.Event{Type: "process_finished", GorunUUID: d.ID, Success: d.Success, TotalTasks: d.TotalTasks, Failed: d.Failed, Skipped: d.Skipped, Duration: int64(d.Duration)})
}

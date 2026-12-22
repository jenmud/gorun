package websrv

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// stateFailed is the task state the store records for a failed task.
const stateFailed = 3

// keepRuns is how many runs "Trim history" keeps.
const keepRuns = 10

// runList lists the saved runs, newest first. The store must be open.
func (a *app) runList(ctx context.Context) ([]store.RunSummary, error) {
	runs, err := a.store.ListRuns(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(runs, func(x, y store.RunSummary) int { return y.StartedAt.Compare(x.StartedAt) })
	return runs, nil
}

// runRow turns a saved run into a row for the history list.
func runRow(s store.RunSummary) ui.RunRow {
	state := "ok"
	switch {
	case !s.MarkedStoppedAt.IsZero():
		state = "stopped"
	case s.Quiet(time.Now()):
		state = "quiet"
	case !s.Finished:
		state = "running"
	case !s.Success:
		state = "failed"
	}
	return ui.RunRow{
		ID:         s.ID,
		Title:      s.Title,
		Hostname:   s.Hostname,
		StartedAt:  s.StartedAt,
		Duration:   s.Duration,
		State:      state,
		Servers:    s.Servers,
		TotalTasks: s.TotalTasks,
		Failed:     s.Failed,
		Skipped:    s.Skipped,
		Schedule:   s.Schedule,
		CheckOnly:  s.CheckOnly,
		Origin:     s.Origin,

		LastEventAt:     s.LastEventAt,
		MarkedStoppedAt: s.MarkedStoppedAt,
		MarkedStoppedBy: s.MarkedStoppedBy,
	}
}

// markStopped records that a run still shown as going has stopped, for someone who knows its
// program ended without saying so. A run this server started and is still running is cancelled
// instead, as it can really be stopped.
func (a *app) markStopped(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a.mu.Lock()
	cancel, live := a.runs[id]
	a.mu.Unlock()
	if live {
		cancel()
		redirectWith(w, r, "/", "That run is still going here, so it is being cancelled instead.", false)
		return
	}
	if a.store == nil {
		redirectWith(w, r, "/history", "History is off, so there is no run to mark.", true)
		return
	}
	ok, err := a.store.MarkRunStopped(r.Context(), id, signedIn(r), time.Now())
	if err != nil {
		redirectWith(w, r, "/history", "Could not mark the run stopped: "+err.Error(), true)
		return
	}
	if !ok {
		redirectWith(w, r, "/history", "That run has already finished.", true)
		return
	}
	slog.InfoContext(r.Context(), "run marked stopped", "run", id, "by", signedIn(r))
	a.mu.Lock()
	if p, ok := a.dash.Processes[id]; ok {
		p.Finished = true
	}
	a.mu.Unlock()
	a.pushDashboard()
	http.Redirect(w, r, "/history/"+url.PathEscape(id), http.StatusSeeOther) // its notice says what happened
}

// historyPage lists the saved runs.
func (a *app) historyPage(w http.ResponseWriter, r *http.Request) {
	msg, _ := flashFrom(r)
	rows := []ui.RunRow{}
	if a.store == nil {
		msg = "History is off, because the database could not be opened."
	} else {
		runs, err := a.runList(r.Context())
		if err != nil {
			msg = "Could not load history: " + err.Error()
		}
		for _, s := range runs {
			rows = append(rows, runRow(s))
		}
	}
	a.page(w, r, "History", "history", ui.HistoryPage(ui.HistoryPageData{Runs: rows, Flash: msg}))
}

// historyDetail shows one saved run with each server's tasks and their output.
func (a *app) historyDetail(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		http.NotFound(w, r)
		return
	}
	d, err := a.store.GetRun(r.Context(), r.PathValue("id"))
	if err != nil || d == nil {
		http.NotFound(w, r)
		return
	}
	blocks := serverBlocks(d)
	// Failed tasks open by default, so their detail is loaded with the page.
	for i := range blocks {
		for j := range blocks[i].Tasks {
			t := &blocks[i].Tasks[j]
			if t.State != stateFailed {
				continue
			}
			full, err := a.store.GetTask(r.Context(), d.ID, t.Server, t.Name)
			if err != nil {
				continue
			}
			t.TaskDetail, t.Loaded = full, true
		}
	}
	summary := runRow(d.RunSummary)
	summary.Servers = len(blocks) // RunDetail.Servers hides the summary's count
	data := ui.RunDetailData{Run: *d, Summary: summary, Servers: blocks}
	data.Flash, data.FlashBad = flashFrom(r)
	if summary.State == "failed" || summary.State == "stopped" {
		data.Again, data.AgainWhy = a.againFor(d)
	}
	a.page(w, r, d.Title, "history", ui.HistoryDetailPage(data))
}

// taskDetail streams one saved task's full detail into the element the history page opened.
func (a *app) taskDetail(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	el := q.Get("el")
	if a.store == nil || !validElementID(el) {
		http.NotFound(w, r)
		return
	}
	runID := r.PathValue("id")
	t, err := a.store.GetTask(r.Context(), runID, q.Get("server"), q.Get("name"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	d, err := a.store.GetRun(r.Context(), runID)
	if err != nil || d == nil {
		http.NotFound(w, r)
		return
	}
	notRun := t.State < 2 && (d.ServerErrors[t.Server] != "" || d.Finished)
	view := ui.TaskView{ID: el, RunID: runID, Address: d.ServerAddress[t.Server], Loaded: true, NotRun: notRun, ServerFailed: d.ServerErrors[t.Server] != "", TaskDetail: t}

	var b strings.Builder
	if err := ui.TaskInspector(view).Render(r.Context(), &b); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.WriteString(w, patch("#"+el, b.String()))
}

// validElementID keeps a client-supplied element id safe to use as a CSS selector.
func validElementID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c == '-' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// serverBlocks groups a run's tasks by the server they ran on. A server that could not be
// reached still gets a block, with the error that stopped it.
func serverBlocks(d *store.RunDetail) []ui.ServerBlock {
	bySrv := map[string][]store.TaskDetail{}
	for _, t := range d.Tasks {
		bySrv[t.Server] = append(bySrv[t.Server], t)
	}

	seen := map[string]bool{}
	var names []string
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, n := range d.Servers {
		add(n)
	}
	for _, n := range slices.Sorted(maps.Keys(d.ServerErrors)) {
		add(n)
	}
	for _, n := range slices.Sorted(maps.Keys(bySrv)) {
		add(n)
	}

	out := make([]ui.ServerBlock, 0, len(names))
	for i, n := range names {
		b := ui.ServerBlock{
			Name:    n,
			Address: d.ServerAddress[n],
			Error:   d.ServerErrors[n],
			EnvVars: d.ServerEnvVars[n],
			Vars:    d.ServerVars[n],
		}
		// Slowest first, so the tasks worth a look lead.
		tasks := slices.Clone(bySrv[n])
		slices.SortStableFunc(tasks, func(x, y store.TaskDetail) int { return cmp.Compare(y.Duration, x.Duration) })
		for j, t := range tasks {
			b.Tasks = append(b.Tasks, ui.TaskView{
				ID:           fmt.Sprintf("task-%d-%d", i, j),
				RunID:        d.ID,
				Address:      b.Address,
				NotRun:       t.State < 2 && (b.Error != "" || d.Finished),
				ServerFailed: b.Error != "",
				TaskDetail:   t,
			})
			b.Duration += t.Duration
			if t.State == stateFailed {
				b.Failed = true
			}
		}
		if b.Error != "" {
			b.Failed = true
		}
		out = append(out, b)
	}
	return out
}

// deleteRun removes one saved run from the history.
func (a *app) deleteRun(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		redirectWith(w, r, "/history", "History is off, so there is nothing to delete.", true)
		return
	}
	if err := a.store.DeleteRun(r.Context(), r.PathValue("id")); err != nil {
		redirectWith(w, r, "/history", "Could not delete the run: "+err.Error(), true)
		return
	}
	redirectWith(w, r, "/history", "Run deleted.", false)
}

// deleteRuns deletes the runs ticked on the History page. A run still going is left alone; one
// that stopped reporting (store.RunSummary.Quiet) can be deleted.
func (a *app) deleteRuns(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		redirectWith(w, r, "/history", "History is off, so there is nothing to delete.", true)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/history", "Could not read the form.", true)
		return
	}
	picked := r.PostForm["run"]
	if len(picked) == 0 {
		redirectWith(w, r, "/history", "Tick the runs to delete first.", true)
		return
	}
	runs, err := a.runList(r.Context())
	if err != nil {
		redirectWith(w, r, "/history", "Could not load history: "+err.Error(), true)
		return
	}
	now := time.Now()
	over := map[string]bool{}
	for _, run := range runs {
		over[run.ID] = run.Finished || run.Quiet(now)
	}
	deleted, running := 0, 0
	for _, id := range picked {
		if !over[id] {
			running++
			continue
		}
		if err := a.store.DeleteRun(r.Context(), id); err != nil {
			redirectWith(w, r, "/history", "Could not delete a run: "+err.Error(), true)
			return
		}
		deleted++
	}
	msg := "Deleted " + plural(deleted, "run") + "."
	if running > 0 {
		msg += " Kept " + plural(running, "run") + " still going."
	}
	redirectWith(w, r, "/history", msg, false)
}

// truncateRuns keeps only the newest saved runs: as many as the form asks, else keepRuns. A run
// still going is never deleted; one that stopped reporting is.
func (a *app) truncateRuns(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		redirectWith(w, r, "/history", "History is off, so there is nothing to trim.", true)
		return
	}
	keep := keepRuns
	if v := strings.TrimSpace(r.FormValue("keep")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			redirectWith(w, r, "/history", "How many runs to keep must be a whole number, 0 or more.", true)
			return
		}
		keep = n
	}
	runs, err := a.runList(r.Context())
	if err != nil {
		redirectWith(w, r, "/history", "Could not load history: "+err.Error(), true)
		return
	}
	deleted, now := 0, time.Now()
	for _, run := range runs[min(keep, len(runs)):] {
		if !run.Finished && !run.Quiet(now) {
			continue
		}
		if err := a.store.DeleteRun(r.Context(), run.ID); err != nil {
			redirectWith(w, r, "/history", "Could not trim history: "+err.Error(), true)
			return
		}
		deleted++
	}
	redirectWith(w, r, "/history", fmt.Sprintf("Kept the newest %s, and deleted %s.", plural(keep, "run"), plural(deleted, "run")), false)
}

// plural is a count with its noun: "1 run", "3 runs".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

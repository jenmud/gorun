package ui

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/jenmud/gorun/internal/store"
)

// Expected is how long runs and tasks usually take, the median of their recent finished runs,
// so the live page can say when a run should end and which task is slower than usual.
type Expected struct {
	Runs  map[string]time.Duration // by run title
	Tasks map[string]time.Duration // by server + "/" + task
	Names map[string]time.Duration // by task, for a server that hasn't run it before
}

// run is how long a run with p's title usually takes, or 0.
func (e *Expected) run(p *ProcessState) time.Duration {
	if e == nil || p.CheckOnly {
		return 0
	}
	return e.Runs[p.Title]
}

// task is how long t usually takes on srv, or 0.
func (e *Expected) task(srv *ServerInfo, t *TaskInfo) time.Duration {
	return e.Usual(srv.Name, t.Name)
}

// Usual is how long task usually takes on server, or on any server when it hasn't run there; 0 when
// it isn't known.
func (e *Expected) Usual(server, task string) time.Duration {
	if e == nil {
		return 0
	}
	if d, ok := e.Tasks[server+"/"+task]; ok {
		return d
	}
	return e.Names[task]
}

// LiveSummary is the strip at the top of the live page: what is going on right now.
type LiveSummary struct {
	Running, Finished, Passed, FailedRuns int
	ServersBusy, TasksRunning             int
	Done, Total                           int  // tasks of the running runs
	Failed                                int  // failed tasks across the page
	Outdated                              bool // a regular check found a server that needs a change
}

// percent is how much of the running runs' work is done.
func (l LiveSummary) percent() int { return l.Done * 100 / max(l.Total, 1) }

// headline says how things are, in a few words.
func (l LiveSummary) headline() string {
	switch {
	case l.Running > 0:
		return plural(l.Running, "run") + " going"
	case l.FailedRuns == 1:
		return "1 run needs a look"
	case l.FailedRuns > 1:
		return itoa(l.FailedRuns) + " runs need a look"
	case l.Finished > 0:
		return "All good"
	}
	return "Ready when you are"
}

// detail is the line under the headline.
func (l LiveSummary) detail() string {
	switch {
	case l.Running > 0:
		return itoa(l.Done) + " of " + plural(l.Total, "task") + " done"
	case l.FailedRuns > 0:
		return "The reasons are below, and the assistant can explain them."
	case l.Outdated:
		return "The last " + plural(l.Finished, "run") + " passed. A server needs a change, below."
	case l.Finished == 1:
		return "The last run passed. Nothing needs you."
	}
	return "The last " + itoa(l.Finished) + " runs passed. Nothing needs you."
}

// symbol and toneClass are the mark beside the headline while nothing is running.
func (l LiveSummary) symbol() string {
	switch {
	case l.FailedRuns > 0:
		return "warn"
	case l.Finished > 0:
		return "ok"
	}
	return "start"
}

func (l LiveSummary) toneClass() string {
	switch {
	case l.FailedRuns > 0:
		return "bg-red-500/15 text-red-300"
	case l.Finished > 0:
		return "bg-emerald-500/15 text-emerald-300"
	}
	return "bg-accent/15 text-accent"
}

// maxChips is how many of a run's servers its card names before "+N more".
const maxChips = 10

// chipDotClass colours a server's dot on a run's card.
func chipDotClass(p *ProcessState, srv *ServerInfo) string {
	switch {
	case serverHasFailed(srv):
		return "bg-red-500"
	case serverProgress(srv) == 100:
		return "bg-emerald-500"
	case serverOver(p, srv):
		return "bg-zinc-500"
	}
	return "animate-pulse bg-accent-400"
}

// serverTally is a server's tasks done and in all, e.g. "3/4".
func serverTally(srv *ServerInfo) string {
	done := 0
	for _, t := range srv.Tasks {
		if t.State >= store.StateDone {
			done++
		}
	}
	return itoa(done) + "/" + itoa(len(srv.Tasks))
}

func liveSummary(s DashboardState) LiveSummary {
	var l LiveSummary
	busy := map[string]bool{}
	for _, p := range s.Processes {
		if p.Finished {
			l.Finished++
			if p.Success {
				l.Passed++
			} else {
				l.FailedRuns++
			}
		} else {
			l.Running++
		}
		for _, name := range p.ServerOrder {
			srv := p.Servers[name]
			for _, t := range srv.Tasks {
				if t.State == store.StateFailed {
					l.Failed++
				}
				if p.Finished {
					continue
				}
				l.Total++
				if t.State >= store.StateDone {
					l.Done++
				}
				if t.State == store.StateRunning {
					l.TasksRunning++
					busy[srv.Name] = true
				}
			}
		}
	}
	l.ServersBusy = len(busy)
	return l
}

// Attention is a failure on the live page worth a look.
type Attention struct {
	Run, Title, Server, Task, Reason string
	Latest                           string // the run it failed in: Run, or a retry of it
	Exit                             int
}

// attention lists the failed tasks and servers that couldn't run, newest run first.
func attention(s DashboardState) []Attention {
	var out []Attention
	for _, uuid := range s.Newest() {
		p := s.Processes[uuid]
		for _, name := range p.ServerOrder {
			srv := p.Servers[name]
			if srv.Error != "" {
				out = append(out, Attention{Run: uuid, Title: p.Title, Server: name, Latest: serverRun(p, srv), Reason: firstLine(srv.Error)})
			}
			for _, tn := range srv.Order {
				t := srv.Tasks[tn]
				if t.State == store.StateFailed {
					out = append(out, Attention{Run: uuid, Title: p.Title, Server: name, Latest: serverRun(p, srv), Task: tn, Exit: t.ExitCode, Reason: firstLine(cmp.Or(t.Error, lastLine(t.Stderr)))})
				}
			}
		}
	}
	return out
}

// runsBy splits the runs, newest first, into running and finished.
func runsBy(s DashboardState, finished bool) []*ProcessState {
	var out []*ProcessState
	for _, uuid := range s.Newest() {
		if p := s.Processes[uuid]; p.Finished == finished {
			out = append(out, p)
		}
	}
	return out
}

// runFilterText is what the live page's filter box matches a run against.
func runFilterText(p *ProcessState) string {
	parts := []string{p.Title, p.UUID, p.Schedule, runStateLabel(p)}
	if o := p.Origin; o != nil {
		parts = append(parts, o.User, o.WebUser, o.CIUser, o.Hostname, o.Trigger)
	}
	for _, name := range p.ServerOrder {
		parts = append(parts, name, p.Servers[name].Address)
		parts = append(parts, p.Servers[name].Order...)
	}
	return strings.ToLower(strings.Join(parts, " "))
}

// runStartedMs is the run's start in Unix milliseconds, for the page's ticking clocks.
func runStartedMs(p *ProcessState) string {
	t := p.clockStart()
	if t.IsZero() {
		return ""
	}
	return itoa64(t.UnixMilli())
}

// runExpectedMs is how long the run usually takes, in milliseconds, or "".
func runExpectedMs(e *Expected, p *ProcessState) string {
	if d := e.run(p); d > 0 {
		return itoa64(d.Milliseconds())
	}
	return ""
}

// runUsually is the line under a run's title about how long it usually takes.
func runUsually(e *Expected, p *ProcessState) string {
	d := e.run(p)
	if d <= 0 {
		return ""
	}
	if p.Finished {
		took := time.Duration(p.Duration)
		switch {
		case took > d*3/2 && took-d > 5*time.Second:
			return "slower than usual (" + formatDuration(d) + ")"
		case took < d*2/3 && d-took > 5*time.Second:
			return "faster than usual (" + formatDuration(d) + ")"
		}
		return "usually " + formatDuration(d)
	}
	return "usually " + formatDuration(d)
}

// taskStartedMs is when a running task started, in Unix milliseconds, or "".
func taskStartedMs(t *TaskInfo) string {
	if t.State != store.StateRunning || t.Started.IsZero() {
		return ""
	}
	return itoa64(t.Started.UnixMilli())
}

// taskExpectedMs is how long the task usually takes on srv, in milliseconds, or "".
func taskExpectedMs(e *Expected, srv *ServerInfo, t *TaskInfo) string {
	if d := e.task(srv, t); d > 0 {
		return itoa64(d.Milliseconds())
	}
	return ""
}

// taskSlow reports whether a finished task took much longer than it usually does.
func taskSlow(e *Expected, srv *ServerInfo, t *TaskInfo) bool {
	d := e.task(srv, t)
	took := time.Duration(t.Duration)
	return d > 0 && t.State >= store.StateDone && took > d*2 && took-d > 5*time.Second
}

// taskUsually is the tooltip on a task's time: how long it usually takes.
func taskUsually(e *Expected, srv *ServerInfo, t *TaskInfo) string {
	if d := e.task(srv, t); d > 0 {
		return "Usually takes " + formatDuration(d) + " here"
	}
	return ""
}

// StateCounts is how many tasks are in each state, for a segmented bar. Done counts tasks that
// changed something or were in place already; the ones left over are waiting.
type StateCounts struct{ Done, Failed, Skipped, Running, Total int }

func (c *StateCounts) add(srv *ServerInfo) {
	for _, t := range srv.Tasks {
		c.Total++
		switch t.State {
		case store.StateDone, store.StateUnchanged, store.StateWouldRun:
			c.Done++
		case store.StateFailed:
			c.Failed++
		case store.StateSkipped:
			c.Skipped++
		case store.StateRunning:
			c.Running++
		}
	}
}

// percent is how many of the tasks are over, however they went.
func (c StateCounts) percent() int {
	return (c.Done + c.Failed + c.Skipped) * 100 / max(c.Total, 1)
}

// title is the bar's tooltip.
func (c StateCounts) title() string {
	return itoa(c.Done) + " done · " + itoa(c.Failed) + " failed · " + itoa(c.Skipped) + " skipped · " +
		itoa(c.Running) + " running · " + itoa(c.Total-c.Done-c.Failed-c.Skipped-c.Running) + " waiting"
}

func countServer(srv *ServerInfo) StateCounts {
	var c StateCounts
	c.add(srv)
	return c
}

func countRun(p *ProcessState) StateCounts {
	var c StateCounts
	for _, name := range p.ServerOrder {
		c.add(p.Servers[name])
	}
	return c
}

// maxEstimate is as far as a running task's bar goes on an estimate: only finishing fills it.
const maxEstimate = 95

// TaskBar is what a task's progress bar shows.
type TaskBar struct {
	Percent      int
	Class, Title string
	Running      bool
	Unknown      bool   // running, with no usual time to go by
	Since, Usual string // while it runs on an estimate: its start and usual time, in milliseconds
}

// barFor is the bar of a task at now.
func barFor(p *ProcessState, srv *ServerInfo, t *TaskInfo, e *Expected, now time.Time) TaskBar {
	switch {
	case notRun(p, srv, t):
		return TaskBar{Title: "Not run"}
	case t.State == store.StatePending:
		return TaskBar{Title: "Waiting"}
	case t.State == store.StateFailed:
		return TaskBar{Percent: 100, Class: "bg-red-500", Title: "Failed"}
	case t.State == store.StateSkipped:
		return TaskBar{Percent: 100, Class: "bg-amber-400", Title: "Skipped"}
	case t.State != store.StateRunning:
		return TaskBar{Percent: 100, Class: "bg-emerald-500", Title: "Done"}
	}
	usual := e.task(srv, t)
	if usual < time.Millisecond || t.Started.IsZero() {
		return TaskBar{Class: "bg-accent-500", Title: "Running", Running: true, Unknown: true}
	}
	return TaskBar{
		Percent: int(min(max(now.Sub(t.Started)*100/usual, 0), maxEstimate)),
		Class:   "bg-accent-500", Title: "An estimate: it usually takes " + formatDuration(usual) + " here",
		Running: true, Since: taskStartedMs(t), Usual: taskExpectedMs(e, srv, t),
	}
}

// valueNow is left out when how far the task has got isn't known, as screen readers expect.
func (b TaskBar) valueNow() templ.Attributes {
	if b.Unknown {
		return nil
	}
	return templ.Attributes{"aria-valuenow": itoa(b.Percent)}
}

// clock lets ui.js move an estimated bar on between updates.
func (b TaskBar) clock() templ.Attributes {
	if b.Since == "" {
		return nil
	}
	return templ.Attributes{"data-fill-from": b.Since, "data-fill-usual": b.Usual, "data-fill-max": itoa(maxEstimate)}
}

// segWidth is a segment's share of the bar as a CSS width.
func segWidth(n, total int) string {
	if total == 0 {
		return "width: 0%"
	}
	return "width: " + strings.TrimRight(strings.TrimRight(strconvF(float64(n)*100/float64(total)), "0"), ".") + "%"
}

// canChange reports whether the viewer may change things: there is no login, or they signed in.
func canChange(ctx context.Context) bool {
	v := viewer(ctx)
	return !v.LoginOn || v.User != ""
}

// lockedTitle is the tooltip on a control the viewer may not use.
const lockedTitle = "Sign in to do this"

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return s
}

func itoa64(n int64) string     { return strconv.FormatInt(n, 10) }
func strconvF(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
func boolAttr(b bool) string    { return strconv.FormatBool(b) }

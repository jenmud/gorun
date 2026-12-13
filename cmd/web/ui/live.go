package ui

import (
	"context"
	"strconv"
	"strings"
	"time"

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
	if e == nil {
		return 0
	}
	if d, ok := e.Tasks[srv.Name+"/"+t.Name]; ok {
		return d
	}
	return e.Names[t.Name]
}

// LiveSummary is the strip at the top of the live page: what is going on right now.
type LiveSummary struct {
	Running, Finished, Passed, FailedRuns int
	ServersBusy, TasksRunning             int
	Done, Total                           int // tasks of the running runs
	Failed                                int // failed tasks across the page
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
				out = append(out, Attention{Run: uuid, Title: p.Title, Server: name, Reason: firstLine(srv.Error)})
			}
			for _, tn := range srv.Order {
				t := srv.Tasks[tn]
				if t.State == store.StateFailed {
					out = append(out, Attention{Run: uuid, Title: p.Title, Server: name, Task: tn, Exit: t.ExitCode, Reason: firstLine(cmpOr(t.Error, lastLine(t.Stderr)))})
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
	t, err := time.Parse(time.RFC3339Nano, p.StartedAt)
	if err != nil {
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

// stateCounts counts a run's tasks by state for its segmented bar: done (changed or in place),
// failed, skipped, running and the rest.
func stateCounts(p *ProcessState) (done, failed, skipped, running, total int) {
	for _, name := range p.ServerOrder {
		for _, t := range p.Servers[name].Tasks {
			total++
			switch t.State {
			case store.StateDone, store.StateUnchanged, store.StateWouldRun:
				done++
			case store.StateFailed:
				failed++
			case store.StateSkipped:
				skipped++
			case store.StateRunning:
				running++
			}
		}
	}
	return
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

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func itoa64(n int64) string     { return strconv.FormatInt(n, 10) }
func strconvF(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
func boolAttr(b bool) string    { return strconv.FormatBool(b) }

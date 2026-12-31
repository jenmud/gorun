package ui

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/store"
)

// TaskInfo is a task of a live run, with its latest state and output.
type TaskInfo struct {
	Name        string
	Description string
	Details     string
	Rerun       string
	State       int
	Duration    int64
	ExitCode    int
	Attempt     int
	Attempts    int
	Command     string
	RanOn       string // the server's distribution and the task's part that ran, when read
	Stdout      string
	Stderr      string
	Error       string   // why it was skipped
	Phase       string   // the step it is in: check, run or verify
	CheckCmd    string   // its check, from the plan, shown before it runs
	CheckCopies bool     // it compares its copies with the server's
	VerifyCmd   string   // its verify, from the plan
	Copies      []string // what it copies to the server before its command, from the plan
	Check       *store.Step
	Verify      *store.Step
	Copy        *CopyInfo // the file it is copying, while it copies one
	Started     time.Time // when the dashboard first heard it running, for its elapsed time
}

// CopyInfo is how far a task's copy has got.
type CopyInfo struct {
	File           string
	Bytes          int64
	Total          int64
	Percent        float64
	BytesPerSecond float64
}

// ServerInfo is a server of a live run, with its tasks in plan order.
type ServerInfo struct {
	Name    string
	Address string
	Error   string // why the server couldn't run its tasks at all
	Order   []string
	Tasks   map[string]*TaskInfo
	Started time.Time // when the dashboard first heard one of its tasks running
	Ended   time.Time // when it last heard one finish

	Retry      *Retry        // the run that carries on its steps after a failure, or nil
	RetryError string        // why its steps couldn't be tried again
	spent      time.Duration // how long its steps took before the retry
}

// ProcessState is one live or just-finished run.
type ProcessState struct {
	UUID        string
	Title       string
	Servers     map[string]*ServerInfo
	ServerOrder []string
	Ended       bool // its own run is over; a retry may still be going
	Finished    bool // it and its retries are over
	Success     bool
	TotalTasks  int
	Failed      int
	Skipped     int
	Duration    int64
	StartedAt   string
	Schedule    string        // the schedule that started the run, or empty
	CheckOnly   bool          // a check-only run: only checks ran
	Origin      *store.Origin // who started the run, where, and with what
	resumed     time.Time     // when its clock began, less the time before a retry
}

// DashboardState is every run the live dashboard shows, in the order it first heard of them.
// Apply keeps it up to date from run events; Newest gives the order they are shown in.
type DashboardState struct {
	Processes    map[string]*ProcessState
	ProcessOrder []string
	// Expect is how long runs and tasks usually take, from the history; nil without one.
	Expect *Expected
	// Watches are the Gorunfiles with bundles checked regularly; their runs show as one line each.
	Watches []Watch
	// Gorunfile is the open Gorunfile, which failed steps are tried again from, or "" without one.
	Gorunfile string
	NoNATS    bool // runs can't start

	retries map[string]retryOf // by the retry's run
}

// Newest lists the runs newest first, as History does: by start time, and in the order they
// were heard of, latest first, for runs whose start the dashboard missed.
func (s DashboardState) Newest() []string {
	out := slices.Clone(s.ProcessOrder)
	slices.Reverse(out)
	started := func(uuid string) time.Time {
		t, _ := time.Parse(time.RFC3339Nano, s.Processes[uuid].StartedAt)
		return t
	}
	slices.SortStableFunc(out, func(a, b string) int { return started(b).Compare(started(a)) })
	return out
}

// process returns the run with the given id, adding it when it is new.
func (s *DashboardState) process(uuid string) *ProcessState {
	if s.Processes == nil {
		s.Processes = make(map[string]*ProcessState)
	}
	if p, ok := s.Processes[uuid]; ok {
		return p
	}
	p := &ProcessState{UUID: uuid, Servers: make(map[string]*ServerInfo)}
	s.Processes[uuid] = p
	s.ProcessOrder = append(s.ProcessOrder, uuid)
	return p
}

// ClearFinished removes all finished (non-running) processes from the dashboard.
func (s *DashboardState) ClearFinished() {
	for _, uuid := range s.ProcessOrder {
		if p, ok := s.Processes[uuid]; ok && p.Finished && !s.isWatch(uuid) {
			delete(s.Processes, uuid)
		}
	}
	filtered := s.ProcessOrder[:0]
	for _, uuid := range s.ProcessOrder {
		if _, ok := s.Processes[uuid]; ok {
			filtered = append(filtered, uuid)
		}
	}
	s.ProcessOrder = filtered
	s.dropRetries()
}

// Apply updates the dashboard with one run event.
func (s *DashboardState) Apply(ev store.Event) {
	uuid := ev.GorunUUID
	if uuid == "" {
		uuid = "unknown"
	}
	if _, ok := s.retries[uuid]; ok {
		p, srv := s.retried(uuid)
		switch {
		case srv == nil || ev.Type == "process_started":
			return
		case ev.Type == "process_finished":
			srv.Retry.Finished = true
			p.settle()
			return
		case ev.Type == "plan":
			srv.insertNew(ev.Tasks)
		}
		uuid = p.UUID
	}
	p := s.process(uuid)

	switch ev.Type {
	case "process_started":
		p.Title = ev.Title
		p.StartedAt = ev.StartedAt
		p.Schedule = ev.Schedule
		p.CheckOnly = ev.CheckOnly
		p.Origin = ev.Origin
		p.Servers = make(map[string]*ServerInfo)
		p.ServerOrder = nil
		p.Ended, p.Finished = false, false
	case "plan":
		if p.Servers == nil {
			p.Servers = make(map[string]*ServerInfo)
		}
		if _, ok := p.Servers[ev.Server]; !ok {
			p.Servers[ev.Server] = &ServerInfo{Name: ev.Server, Address: ev.Address, Tasks: make(map[string]*TaskInfo)}
			p.ServerOrder = append(p.ServerOrder, ev.Server)
		}
		srv := p.Servers[ev.Server]
		srv.Address = ev.Address
		meta := make(map[string]store.TaskMeta, len(ev.TaskMeta))
		for _, m := range ev.TaskMeta {
			meta[m.Name] = m
		}
		for _, name := range ev.Tasks {
			t, ok := srv.Tasks[name]
			if !ok {
				t = &TaskInfo{Name: name}
				srv.Tasks[name] = t
				srv.Order = append(srv.Order, name)
			}
			if m, ok := meta[name]; ok {
				t.Description = m.Description
				t.Details = m.Details
				t.Rerun = m.Rerun
				t.CheckCmd, t.CheckCopies, t.VerifyCmd = m.Check, m.CheckCopies, m.Verify
				t.Copies = m.Copies
			}
		}
	case "task":
		if p.Servers == nil {
			p.Servers = make(map[string]*ServerInfo)
		}
		srv, ok := p.Servers[ev.Server]
		if !ok {
			srv = &ServerInfo{Name: ev.Server, Tasks: make(map[string]*TaskInfo)}
			p.Servers[ev.Server] = srv
			p.ServerOrder = append(p.ServerOrder, ev.Server)
		}
		t, ok := srv.Tasks[ev.Task]
		if !ok {
			t = &TaskInfo{Name: ev.Task}
			srv.Tasks[ev.Task] = t
			srv.Order = append(srv.Order, ev.Task)
		}
		if ev.State == store.StateRunning && t.State != store.StateRunning {
			t.Started = time.Now()
			if srv.Started.IsZero() {
				srv.Started = t.Started.Add(-srv.spent)
			}
		}
		if ev.State >= store.StateDone {
			srv.Ended = time.Now()
		}
		t.State = ev.State
		t.Copy = nil
		t.Duration = ev.Duration
		t.ExitCode = ev.ExitCode
		t.Attempt = ev.Attempt
		t.Attempts = ev.Attempts
		if ev.Phase != "check" && ev.Phase != "verify" || ev.State != store.StateRunning {
			t.Command = ev.Command // a running check or verify carries its own command, not the task's
		}
		t.Check, t.Verify = ev.Check, ev.Verify
		if ran := gorun.RanOn(ev.OS, ev.Variant); ran != "" {
			t.RanOn = ran
		}
		t.Stdout = ev.Stdout
		t.Stderr = ev.Stderr
		t.Error = ev.Error
		t.Phase = ev.Phase
	case "copy_progress":
		srv, ok := p.Servers[ev.Server]
		if !ok {
			return
		}
		t, ok := srv.Tasks[ev.Task]
		if !ok || t.State != 1 {
			return
		}
		if ev.Done {
			t.Copy = nil
			return
		}
		t.Copy = &CopyInfo{File: ev.File, Bytes: ev.Bytes, Total: ev.Total, Percent: ev.Percent, BytesPerSecond: ev.BytesPerSecond}
	case "server_error":
		srv, ok := p.Servers[ev.Server]
		if !ok {
			srv = &ServerInfo{Name: ev.Server, Tasks: make(map[string]*TaskInfo)}
			p.Servers[ev.Server] = srv
			p.ServerOrder = append(p.ServerOrder, ev.Server)
		}
		srv.Error = ev.Error
		if srv.Error == "" {
			srv.Error = "the server failed before running its tasks (no reason was reported)"
		}
	case "process_finished":
		// finished runs stay until cleared, so their output can be viewed
		p.Ended = true
		p.Success = ev.Success
		p.TotalTasks = ev.TotalTasks
		p.Failed = ev.Failed
		p.Skipped = ev.Skipped
		p.Duration = ev.Duration
		p.settle()
	}
}

// processDone is how many of the run's tasks have finished.
func processDone(p *ProcessState) int {
	n := 0
	for _, name := range p.ServerOrder {
		for _, t := range p.Servers[name].Tasks {
			if t.State >= 2 {
				n++
			}
		}
	}
	return n
}

// processTotal is how many tasks the run has.
func processTotal(p *ProcessState) int {
	n := 0
	for _, name := range p.ServerOrder {
		n += len(p.Servers[name].Tasks)
	}
	return n
}

// serverProgress is the percentage of the server's tasks that have finished.
func serverProgress(srv *ServerInfo) int {
	total := len(srv.Tasks)
	if total == 0 {
		return 0
	}
	done := 0
	for _, t := range srv.Tasks {
		if t.State >= 2 {
			done++
		}
	}
	return done * 100 / total
}

// itoa is strconv.Itoa, short enough to use in templates.
func itoa(n int) string {
	return strconv.Itoa(n)
}

// serverBoxClass is the CSS of a server's box, red when it has failed.
func serverBoxClass(failed bool) string {
	if failed {
		return "rounded-xl bg-red-500/10 p-3"
	}
	return "rounded-xl bg-zinc-950/60 p-3"
}

// serverHasFailed reports whether the server, or one of its tasks, failed.
func serverHasFailed(srv *ServerInfo) bool {
	if srv.Error != "" {
		return true
	}
	for _, t := range srv.Tasks {
		if t.State == 3 {
			return true
		}
	}
	return false
}

// processHasFailed reports whether any of the run's servers failed.
func processHasFailed(p *ProcessState) bool {
	for _, name := range p.ServerOrder {
		if serverHasFailed(p.Servers[name]) {
			return true
		}
	}
	return false
}

// serversFailed counts the servers that couldn't run their tasks at all.
func serversFailed(p *ProcessState) int {
	n := 0
	for _, name := range p.ServerOrder {
		if p.Servers[name].Error != "" {
			n++
		}
	}
	return n
}

// notRun reports whether a task will never run: its server failed, or the run ended first.
func notRun(p *ProcessState, srv *ServerInfo, t *TaskInfo) bool {
	return t.State < 2 && (srv.Error != "" || serverOver(p, srv))
}

// serverSummary is the one line a collapsed server shows: the step it is on, or how they went.
func serverSummary(p *ProcessState, srv *ServerInfo) string {
	total := len(srv.Order)
	if srv.Error != "" {
		return "failed to connect · " + tasksNotRun(total)
	}
	var running, failed []int
	done := 0
	for i, name := range srv.Order {
		switch t := srv.Tasks[name]; {
		case t.State == store.StateRunning:
			running = append(running, i)
		case t.State == store.StateFailed:
			failed = append(failed, i)
			done++
		case t.State >= store.StateDone:
			done++
		}
	}
	step := func(i int) string { return "Step " + itoa(i+1) + " of " + itoa(total) }
	title := func(i int) string {
		t := srv.Tasks[srv.Order[i]]
		return cmp.Or(t.Description, t.Name)
	}
	line := itoa(done) + " of " + plural(total, "step") + " done"
	if p.CheckOnly && done == total && len(failed) == 0 {
		return willChange(countDryRun(srv))
	}
	if done == total && total > 1 {
		line = "All " + line[strings.Index(line, " of ")+4:]
	}
	switch c := serverCopy(srv); {
	case c != nil:
		line = "↑ " + copyName(c) + " " + copyPercent(c) + " · " + line
	case len(running) == 1:
		line = step(running[0]) + ": " + title(running[0])
	case len(running) > 1:
		line = plural(len(running), "step") + " running · " + line
	case len(failed) == 1:
		return "Failed: " + title(failed[0])
	}
	if len(failed) > 0 {
		line += " · " + itoa(len(failed)) + " failed"
	}
	return line
}

// serverLineClass colours that line: red for a failure, amber when a dry run found changes.
func serverLineClass(p *ProcessState, srv *ServerInfo) string {
	switch {
	case serverHasFailed(srv):
		return "text-red-300"
	case p.CheckOnly && countDryRun(srv).Change > 0:
		return "text-amber-300"
	}
	return "text-zinc-400"
}

// serverNotRunNote says how many of the server's tasks did not run.
func serverNotRunNote(srv *ServerInfo) string { return notRunNote(len(srv.Tasks)) }

// StepMark is how a step's circle looks: an icon once it is over, else its number.
type StepMark struct{ Icon, Class string }

// stepMarkFor is the circle for a task's state.
func stepMarkFor(p *ProcessState, srv *ServerInfo, t *TaskInfo) StepMark {
	switch {
	case notRun(p, srv, t):
		return StepMark{Class: "opacity-50"}
	case t.State == store.StateRunning:
		return StepMark{Class: "step-running"}
	case t.State == store.StateDone:
		return StepMark{Icon: "ok", Class: "step-done"}
	case t.State == store.StateUnchanged:
		return StepMark{Icon: "ok", Class: "step-unchanged"}
	case t.State == store.StateWouldRun:
		return StepMark{Class: "step-would"}
	case t.State == store.StateFailed:
		return StepMark{Icon: "bad", Class: "step-failed"}
	case t.State == store.StateSkipped:
		return StepMark{Icon: "minus", Class: "step-skipped"}
	}
	return StepMark{}
}

// maxDots is how many steps a server's line shows as dots.
const maxDots = 16

// serverKey is what the page remembers a server being open or closed by. It changes when the server
// fails, so that opens it whatever it was before, and it can still be closed.
func serverKey(p *ProcessState, srv *ServerInfo) string {
	key := p.UUID + "/" + srv.Name
	if srv.Retry != nil {
		key += "/" + srv.Retry.Run
	}
	if serverHasFailed(srv) {
		key += "/failed"
	}
	return key
}

// openFailed starts a server that failed open, so the step that went wrong shows, and keeps it open
// while its steps are tried again.
func openFailed(srv *ServerInfo) templ.Attributes {
	if !serverHasFailed(srv) && srv.Retry == nil {
		return nil
	}
	return templ.Attributes{"open": true, "data-open": true}
}

// stepStatus is the line under a step: how long it took or usually takes, or why it has no time.
// The page keeps a running step's clock itself.
func stepStatus(p *ProcessState, srv *ServerInfo, t *TaskInfo, e *Expected) string {
	usually := ""
	if d := e.task(srv, t); d > 0 && !p.CheckOnly {
		usually = "usually " + formatDuration(d)
	}
	took := formatDuration(time.Duration(t.Duration))
	switch {
	case notRun(p, srv, t):
		return "Not run"
	case t.State == store.StatePending && usually != "":
		return "U" + usually[1:]
	case t.State == store.StatePending:
		return "Waiting"
	case t.State == store.StateSkipped:
		return cmp.Or(skippedFor(srv, t), "Skipped")
	case t.State == store.StateWouldRun:
		status := "Will change"
		if planCheck(t) == "" {
			status = "Will run: it has no check to tell if it is already done"
		}
		if d := e.task(srv, t); d > 0 {
			status += ", usually " + formatDuration(d)
		}
		return status
	case t.State == store.StateUnchanged && t.Duration <= 0:
		return "Already done"
	case t.State == store.StateUnchanged:
		return "Already done, checked in " + took
	case t.State == store.StateFailed && t.Duration <= 0:
		return "Failed"
	case t.State == store.StateFailed:
		return "Failed after " + took
	case t.Duration <= 0:
		return "Done"
	case usually != "":
		return "Took " + took + ", " + usually
	}
	return "Took " + took
}

// DryRun is what a check-only run found: the steps that would change something, and the rest.
type DryRun struct {
	Total, Change int
	Servers       int  // servers with a step to change
	Unsure        bool // one of the steps to change has no check, so it may be done already
}

func countDryRun(servers ...*ServerInfo) DryRun {
	var c DryRun
	for _, srv := range servers {
		before := c.Change
		for _, t := range srv.Tasks {
			c.Total++
			if t.State == store.StateWouldRun {
				c.Change++
				c.Unsure = c.Unsure || planCheck(t) == ""
			}
		}
		if c.Change > before {
			c.Servers++
		}
	}
	return c
}

// dryRunOf is what the finished check-only run p found.
func dryRunOf(p *ProcessState) DryRun {
	servers := make([]*ServerInfo, 0, len(p.Servers))
	for _, srv := range p.Servers {
		servers = append(servers, srv)
	}
	return countDryRun(servers...)
}

// willChange says how many steps have something to do.
func willChange(c DryRun) string {
	switch {
	case c.Change == 0:
		return "Nothing to change"
	case c.Unsure:
		return itoa(c.Change) + " of " + plural(c.Total, "step") + " will run"
	}
	return itoa(c.Change) + " of " + plural(c.Total, "step") + " will change"
}

// runChangesLabel is the button that does what a dry run found.
func runChangesLabel(c DryRun) string {
	if c.Unsure {
		return "Run " + plural(c.Change, "step")
	}
	return "Run " + plural(c.Change, "change")
}

// Changes lists the servers the dry run uuid found something to do on, each with all its steps: a
// change may give a later step something to do, and the checks skip the rest. It reports whether
// uuid is a finished dry run on the page.
func (s *DashboardState) Changes(uuid string) ([]AgainServer, bool) {
	p := s.Processes[uuid]
	if p == nil || !p.CheckOnly || !p.Finished {
		return nil, false
	}
	var out []AgainServer
	for _, name := range p.ServerOrder {
		srv := p.Servers[name]
		if s.isWatch(uuid) && len(outdatedSteps(srv)) == 0 {
			continue // its steps without a check are no reason to run anything
		}
		if countDryRun(srv).Change > 0 {
			out = append(out, AgainServer{Name: name, Tasks: slices.Clone(srv.Order)})
		}
	}
	return out, true
}

// Remove takes a run off the page.
func (s *DashboardState) Remove(uuid string) {
	delete(s.Processes, uuid)
	s.ProcessOrder = slices.DeleteFunc(s.ProcessOrder, func(id string) bool { return id == uuid })
	s.dropRetries()
}

// dropRetries forgets the retries of runs that are off the page.
func (s *DashboardState) dropRetries() {
	maps.DeleteFunc(s.retries, func(_ string, of retryOf) bool { return s.Processes[of.card] == nil })
}

// runningWord says which part of a running step is going on.
func runningWord(t *TaskInfo) string {
	switch t.Phase {
	case "check":
		return "Checking "
	case "verify":
		return "Verifying "
	}
	return "Running "
}

// serverSinceMs is when a server that still has work going or to do began, in Unix milliseconds, or "".
func serverSinceMs(p *ProcessState, srv *ServerInfo) string {
	if serverOver(p, srv) || srv.Error != "" || srv.Started.IsZero() || countServer(srv).percent() == 100 {
		return ""
	}
	return itoa64(srv.Started.UnixMilli())
}

// serverTook is how long a server's steps took from the first to the last, or "".
func serverTook(srv *ServerInfo) string {
	if srv.Started.IsZero() || !srv.Ended.After(srv.Started) {
		return ""
	}
	return "took " + formatDuration(srv.Ended.Sub(srv.Started))
}

// taskHint explains a task's state in a sentence.
func taskHint(p *ProcessState, srv *ServerInfo, t *TaskInfo) string {
	switch {
	case srv.Error != "" && t.State < 2:
		return "Did not run: the server could not be used. See the error above."
	case notRun(p, srv, t):
		return "Did not run: the run ended before this task started."
	default:
		return hintFor(t.State)
	}
}

// tasksNotRun counts tasks that did not run, e.g. "1 task not run".
func tasksNotRun(n int) string {
	if n == 1 {
		return "1 task not run"
	}
	return itoa(n) + " tasks not run"
}

// errorTitle names what a task's error message explains.
func errorTitle(t *TaskInfo) string {
	if t.State == 4 {
		return "Why it was skipped"
	}
	return "Why it failed"
}

// serverCopy is a copy one of the server's tasks is making, if any, for its summary line.
func serverCopy(srv *ServerInfo) *CopyInfo {
	for _, name := range srv.Order {
		if t := srv.Tasks[name]; t != nil && t.Copy != nil {
			return t.Copy
		}
	}
	return nil
}

// Active sums the runs that haven't finished: how many, and their tasks done and in all.
func (s DashboardState) Active() (runs, done, total int) {
	for _, p := range s.withoutWatches().Processes {
		if p == nil || p.Finished {
			continue
		}
		runs++
		done += processDone(p)
		total += processTotal(p)
	}
	return runs, done, total
}

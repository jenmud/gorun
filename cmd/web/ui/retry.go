package ui

import (
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jenmud/gorun/internal/store"
)

// Retry is a run that carries on a server's steps from the one that failed. It is a run of its own in
// the history; on Live its events move the steps of the card it was started from.
type Retry struct {
	Run      string
	Finished bool
	before   ServerInfo // the server as it was, to go back to when the run can't start
}

// Gate is whether a card's steps can be tried again from here, and why not. With neither, the page
// says nothing: there is no Gorunfile to run from.
type Gate struct {
	OK  bool
	Why string
}

// gate is whether p's failed steps can be tried again: a task of the same name in another Gorunfile
// may be a different command.
func (s DashboardState) gate(p *ProcessState) Gate {
	switch {
	case s.Gorunfile == "":
		return Gate{}
	case p.Origin == nil || p.Origin.Gorunfile != s.Gorunfile:
		return Gate{Why: "To try this again from here, open the Gorunfile it used first."}
	case s.NoNATS:
		return Gate{Why: "NATS is not running, so this can't be tried again from here."}
	}
	return Gate{OK: true}
}

// finishedOK reports whether t did what it had to.
func finishedOK(t *TaskInfo) bool {
	return t.State == store.StateDone || t.State == store.StateUnchanged || t.State == store.StateWouldRun
}

// serverOver reports whether nothing more will run on srv: the run behind its steps has ended.
func serverOver(p *ProcessState, srv *ServerInfo) bool {
	if srv.Retry != nil {
		return srv.Retry.Finished
	}
	return p.Finished || p.Ended
}

// serverIdle reports whether srv has no step running or waiting, though its run may go on elsewhere.
func serverIdle(p *ProcessState, srv *ServerInfo) bool {
	return srv.Error != "" || serverOver(p, srv) || countServer(srv).percent() == 100
}

// Unfinished splits the steps of a server with a failure into those to try again, in order, and those
// that are done. It returns no steps to try when there are none, or while the server is still busy.
func (s *DashboardState) Unfinished(card, server string) (todo, done []string) {
	p := s.Processes[card]
	if p == nil || p.Servers[server] == nil {
		return nil, nil
	}
	srv := p.Servers[server]
	if !serverHasFailed(srv) || !serverIdle(p, srv) {
		return nil, nil
	}
	for _, name := range srv.Order {
		if finishedOK(srv.Tasks[name]) {
			done = append(done, name)
		} else {
			todo = append(todo, name)
		}
	}
	return todo, done
}

// StartRetry puts the server's unfinished steps back to waiting, for run to do. It reports false when
// there are none, such as when someone else just started them.
func (s *DashboardState) StartRetry(card, server, run string) bool {
	todo, _ := s.Unfinished(card, server)
	if len(todo) == 0 {
		return false
	}
	p := s.Processes[card]
	srv := p.Servers[server]
	before := *srv
	srv.Order, srv.Tasks = slices.Clone(srv.Order), maps.Clone(srv.Tasks)
	for _, name := range todo {
		t := srv.Tasks[name]
		srv.Tasks[name] = &TaskInfo{Name: t.Name, Description: t.Description, Details: t.Details, Rerun: t.Rerun,
			CheckCmd: t.CheckCmd, CheckCopies: t.CheckCopies, VerifyCmd: t.VerifyCmd, Copies: t.Copies}
	}
	if srv.Ended.After(srv.Started) && !srv.Started.IsZero() {
		srv.spent = srv.Ended.Sub(srv.Started)
	}
	srv.Started, srv.Ended = time.Time{}, time.Time{}
	srv.Error, srv.RetryError = "", ""
	srv.Retry = &Retry{Run: run, before: before}
	if p.Finished {
		p.resumed = time.Now().Add(-time.Duration(p.Duration)) // the time nobody was working doesn't count
	}
	if s.retries == nil {
		s.retries = map[string]retryOf{}
	}
	s.retries[run] = retryOf{card, server}
	p.settle()
	return true
}

// RetryNotStarted puts a server back as it was before run, which ended without running anything, and
// says why. It reports whether run was a retry.
func (s *DashboardState) RetryNotStarted(run, why string) bool {
	p, srv := s.retried(run)
	if srv == nil {
		return false
	}
	*srv = srv.Retry.before
	srv.RetryError = why
	delete(s.retries, run)
	p.settle()
	return true
}

// RetryProblem says on a server's failed step why it couldn't be tried again.
func (s *DashboardState) RetryProblem(card, server, why string) {
	if p := s.Processes[card]; p != nil && p.Servers[server] != nil {
		p.Servers[server].RetryError = why
	}
}

// retryOf is the card and server a retry belongs to.
type retryOf struct{ card, server string }

// retried is the card and server whose steps run is doing, or nil when it isn't a retry.
func (s *DashboardState) retried(run string) (*ProcessState, *ServerInfo) {
	of, ok := s.retries[run]
	if !ok || s.Processes[of.card] == nil {
		return nil, nil
	}
	p := s.Processes[of.card]
	srv := p.Servers[of.server]
	if srv == nil || srv.Retry == nil || srv.Retry.Run != run {
		return nil, nil
	}
	return p, srv
}

// Card is the run on the page that run's steps show on: itself, or the one it tries again; nil for neither.
func (s *DashboardState) Card(run string) *ProcessState {
	if p, _ := s.retried(run); p != nil {
		return p
	}
	return s.Processes[run]
}

// RunsOf lists the runs behind a card that may still be going: its own, and its retries.
func (s *DashboardState) RunsOf(card string) []string {
	runs := []string{card}
	if p := s.Processes[card]; p != nil {
		for _, name := range p.ServerOrder {
			if r := p.Servers[name].Retry; r != nil && !r.Finished {
				runs = append(runs, r.Run)
			}
		}
	}
	return runs
}

// End marks a run over that never said so itself.
func (s *DashboardState) End(run string) {
	if p, srv := s.retried(run); srv != nil {
		srv.Retry.Finished = true
		p.settle()
	} else if p := s.Processes[run]; p != nil {
		p.Ended = true
		p.settle()
	}
}

// settle works out whether the card is over: its own run and every retry. One with retries passed when
// every step ended well, whichever run did it.
func (p *ProcessState) settle() {
	was, tried, going, ok := p.Finished, false, false, true
	for _, srv := range p.Servers {
		if srv.Retry != nil {
			tried = true
			going = going || !srv.Retry.Finished
		}
		ok = ok && srv.Error == ""
		for _, t := range srv.Tasks {
			ok = ok && finishedOK(t)
		}
	}
	p.Finished = p.Ended && !going
	if !p.Finished || !tried {
		return
	}
	p.Success = ok
	if start := p.clockStart(); !was && !start.IsZero() {
		p.Duration = int64(time.Since(start))
	}
}

// clockStart is when the run's clock began; a retry carries on from where it stopped.
func (p *ProcessState) clockStart() time.Time {
	if !p.resumed.IsZero() {
		return p.resumed
	}
	t, _ := time.Parse(time.RFC3339Nano, p.StartedAt)
	return t
}

// insertNew adds the planned steps the server doesn't have yet to its order, each before the step it
// was planned ahead of: the Gorunfile may have changed since the step failed.
func (srv *ServerInfo) insertNew(planned []string) {
	for i, name := range planned {
		if srv.Tasks[name] != nil {
			continue
		}
		at := len(srv.Order)
		for _, next := range planned[i+1:] {
			if j := slices.Index(srv.Order, next); j >= 0 {
				at = j
				break
			}
		}
		srv.Order = slices.Insert(srv.Order, at, name)
		srv.Tasks[name] = &TaskInfo{Name: name}
	}
}

// serverRun is the run that did a server's latest steps.
func serverRun(p *ProcessState, srv *ServerInfo) string {
	if srv.Retry != nil {
		return srv.Retry.Run
	}
	return p.UUID
}

// firstFailed is the index of the server's first failed step, which has the button, or -1.
func firstFailed(srv *ServerInfo) int {
	return slices.IndexFunc(srv.Order, func(name string) bool { return srv.Tasks[name].State == store.StateFailed })
}

// retryAction is the click that tries a server's steps again, in place.
func retryAction(p *ProcessState, srv *ServerInfo) string {
	q := url.Values{"run": {p.UUID}, "server": {srv.Name}}.Encode()
	return "@post('/run/retry?" + strings.ReplaceAll(q, "'", "%27") + "')"
}

// retryNote says what trying again runs.
func retryNote(p *ProcessState, srv *ServerInfo) string {
	n := 0
	for _, t := range srv.Tasks {
		if !finishedOK(t) {
			n++
		}
	}
	what := "Runs this step"
	if p.CheckOnly {
		what = "Checks this step"
	}
	switch {
	case srv.Error != "" && p.CheckOnly:
		what = "Checks " + plural(n, "step")
	case srv.Error != "":
		what = "Runs " + plural(n, "step")
	case n == 2:
		what += " and the one after it that didn't finish"
	case n > 2:
		what += " and the " + itoa(n-1) + " after it that didn't finish"
	}
	return what + ", from the Gorunfile as it is saved now."
}

// failedView is a failed step of a live run as History sees it, for its error and likely fix.
func failedView(t *TaskInfo) TaskView {
	return TaskView{TaskDetail: store.TaskDetail{Name: t.Name, State: t.State, ExitCode: t.ExitCode, Stdout: t.Stdout, Stderr: t.Stderr, Verify: t.Verify}}
}

// skippedFor says which step a skipped one needed, by its number, or "".
func skippedFor(srv *ServerInfo, t *TaskInfo) string {
	_, rest, ok := strings.Cut(t.Error, "dependent task (")
	if !ok {
		return ""
	}
	dep, _, _ := strings.Cut(rest, ") failed")
	if i := slices.Index(srv.Order, dep); i >= 0 {
		return "Not run, because it needs step " + itoa(i+1)
	}
	return ""
}

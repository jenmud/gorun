package ui

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/store"
)

// Watch is a Gorunfile with bundles gorun checks at the same times, and the runs that checked them.
type Watch struct {
	Path      string // as a run's origin names it
	Name      string // tells it apart from the other stored Gorunfiles; empty with only one
	Several   bool   // the Gorunfile has other bundles checked at other times
	Bundles   []string
	When      string    // when they are checked, in words
	Next      time.Time // the next time
	Open      bool      // it is the open Gorunfile, so its changes can be run from here
	NoServers bool      // no server lists a task of these bundles
	Running   string    // the check going on, by run id
	Last      string    // the last check that finished
	Error     string    // why the last check didn't start
}

// WatchTimes are the times to check that the bundle forms suggest, with what they are in words.
var WatchTimes = []HelpRow{
	{gorun.WatchDaily, "every day at 07:00"},
	{"0 7,19 * * *", "every day at 07:00 and 19:00"},
	{"0 7 * * 1-5", "weekdays at 07:00"},
	{"0 7 * * 1", "Mondays at 07:00"},
	{"0 */6 * * *", "every 6 hours"},
	{"0 * * * *", "every hour"},
}

// WatchWhen says when b is checked: in words for the suggested times, else as its cron pattern.
func WatchWhen(b gorun.Bundle) string {
	cron, zone := b.WatchTime()
	when := "on cron " + cron
	if i := slices.IndexFunc(WatchTimes, func(r HelpRow) bool { return r.Code == cron }); i >= 0 {
		when = WatchTimes[i].Text
	}
	if zone != "" {
		when += " (" + zone + ")"
	}
	return when
}

// Outdated is a server that needs a change: the steps whose check found something to do.
type Outdated struct {
	Server string   `json:"server"`
	Tasks  []string `json:"tasks"`
	Titles []string `json:"-"` // their descriptions, or names without one
}

// isWatch reports whether a run is a regular check, which shows as a line and not as a run.
func (s DashboardState) isWatch(uuid string) bool {
	return slices.ContainsFunc(s.Watches, func(w Watch) bool { return uuid != "" && (uuid == w.Running || uuid == w.Last) })
}

// withoutWatches is the state with only the runs people and schedules started.
func (s DashboardState) withoutWatches() DashboardState {
	if len(s.Watches) == 0 {
		return s
	}
	s.Processes = maps.Clone(s.Processes)
	maps.DeleteFunc(s.Processes, func(id string, _ *ProcessState) bool { return s.isWatch(id) })
	s.ProcessOrder = slices.DeleteFunc(slices.Clone(s.ProcessOrder), s.isWatch)
	return s
}

// Busy reports whether a run that isn't a regular check is going on the Gorunfile at path. One that
// started over a day ago has most likely stopped without saying so.
func (s DashboardState) Busy(path string) bool {
	for _, p := range s.withoutWatches().Processes {
		if p.Finished || p.Origin == nil || p.Origin.Gorunfile != path {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, p.StartedAt); err == nil && time.Since(t) < 24*time.Hour {
			return true
		}
	}
	return false
}

// everyTime reports whether t is meant to run every time, written check = "false": it is never out of
// date, though its check always says there is something to do.
func everyTime(t *TaskInfo) bool { return strings.TrimSpace(planCheck(t)) == "false" }

// outdatedSteps are the steps of srv whose check found something to do. One without a check isn't
// among them: nothing says whether it is done.
func outdatedSteps(srv *ServerInfo) []*TaskInfo {
	var out []*TaskInfo
	for _, name := range srv.Order {
		if t := srv.Tasks[name]; t.State == store.StateWouldRun && planCheck(t) != "" && !everyTime(t) {
			out = append(out, t)
		}
	}
	return out
}

// outdated reports whether a regular check found a server that needs a change.
func (s DashboardState) outdated() bool {
	return slices.ContainsFunc(s.Watches, func(w Watch) bool {
		r, _ := s.WatchResult(w.Last)
		return len(r.Outdated) > 0
	})
}

// WatchResult is what a regular check found.
type WatchResult struct {
	Servers  int
	Outdated []Outdated
	Failed   []string // servers that couldn't be checked, or not all of them
	NoCheck  []string // tasks without a check
	Steps    int      // across the servers, without those meant to run every time
	Unknown  int      // of those, how many have no check
	At       time.Time
}

// WatchResult is what the run uuid found; the bool is false when it isn't a finished run here.
func (s DashboardState) WatchResult(uuid string) (WatchResult, bool) {
	p := s.Processes[uuid]
	if p == nil || !p.Finished {
		return WatchResult{}, false
	}
	r := WatchResult{Servers: len(p.ServerOrder)}
	r.At, _ = time.Parse(time.RFC3339Nano, p.StartedAt)
	for _, name := range p.ServerOrder {
		srv := p.Servers[name]
		if steps := outdatedSteps(srv); len(steps) > 0 {
			o := Outdated{Server: name}
			for _, t := range steps {
				o.Tasks = append(o.Tasks, t.Name)
				o.Titles = append(o.Titles, cmp.Or(t.Description, t.Name))
			}
			r.Outdated = append(r.Outdated, o)
		}
		failed := srv.Error != ""
		for _, tn := range srv.Order {
			t := srv.Tasks[tn]
			if everyTime(t) {
				continue
			}
			r.Steps++
			switch {
			case t.State == store.StateWouldRun && planCheck(t) == "":
				r.Unknown++
				if !slices.Contains(r.NoCheck, tn) {
					r.NoCheck = append(r.NoCheck, tn)
				}
			case t.State != store.StateWouldRun && t.State != store.StateUnchanged:
				failed = true
			}
		}
		if failed {
			r.Failed = append(r.Failed, name)
		}
	}
	return r, true
}

// Changes is how many steps need a change, on every server.
func (r WatchResult) Changes() int {
	n := 0
	for _, o := range r.Outdated {
		n += len(o.Tasks)
	}
	return n
}

// Needs says which servers need a change, or is empty when none does.
func (r WatchResult) Needs() string {
	switch len(r.Outdated) {
	case 0:
		return ""
	case 1:
		return r.Outdated[0].Server + " needs " + plural(r.Changes(), "change")
	}
	return itoa(len(r.Outdated)) + " servers need " + plural(r.Changes(), "change")
}

// Unreached says which servers couldn't be checked, or is empty when all were.
func (r WatchResult) Unreached() string {
	switch len(r.Failed) {
	case 0:
		return ""
	case 1:
		return r.Failed[0] + " couldn't be checked"
	}
	return itoa(len(r.Failed)) + " servers couldn't be checked"
}

// Unchecked says how many steps have no check, or is empty when all have one.
func (r WatchResult) Unchecked() string {
	if r.Unknown == 0 {
		return ""
	}
	have := " have no check, so gorun can't tell if they are done"
	if r.Unknown == 1 {
		have = " has no check, so gorun can't tell if it is done"
	}
	return itoa(r.Unknown) + " of " + plural(r.Steps, "step") + have
}

// Rest says how the servers are that need no change and could be checked, when others do or couldn't.
func (r WatchResult) Rest() string {
	bad := slices.Clone(r.Failed)
	for _, o := range r.Outdated {
		if !slices.Contains(bad, o.Server) {
			bad = append(bad, o.Server)
		}
	}
	n := r.Servers - len(bad)
	switch {
	case n <= 0 || len(bad) == 0:
		return ""
	case r.Unknown > 0:
		return "Nothing to change on the other " + plural(n, "server")
	case n == 1:
		return "The other server is fine"
	}
	return "The other " + itoa(n) + " servers are fine"
}

// headline is the line on Live. It says the servers are as they should be only when every step has
// a check that said so.
func (r WatchResult) headline() string {
	switch {
	case len(r.Outdated) > 0:
		return r.Needs()
	case len(r.Failed) > 0:
		return r.Unreached()
	case r.Unknown == r.Steps:
		return "gorun can't tell if your servers are up to date"
	case r.Unknown > 0:
		return "Nothing to change on " + plural(r.Servers, "server")
	case r.Servers == 1:
		return "Your server is as it should be"
	}
	return "All " + itoa(r.Servers) + " servers are as they should be"
}

// notes are the shorter facts under the headline.
func (r WatchResult) notes() []string {
	notes := []string{r.Rest(), r.Unchecked()}
	if len(r.Outdated) > 0 {
		notes = append(notes, r.Unreached())
	}
	return slices.DeleteFunc(notes, func(s string) bool { return s == "" })
}

func (r WatchResult) dotClass() string {
	switch {
	case len(r.Outdated) > 0 || len(r.Failed) > 0:
		return "bg-amber-400"
	case r.Unknown == r.Steps:
		return "bg-zinc-500"
	}
	return "bg-emerald-500"
}

// toRun are the steps the line's button runs: all of those servers' steps, as for a dry run.
func (s DashboardState) toRun(uuid string) DryRun {
	var servers []*ServerInfo
	for _, srv := range s.Processes[uuid].Servers {
		if len(outdatedSteps(srv)) > 0 {
			servers = append(servers, srv)
		}
	}
	c := countDryRun(servers...)
	for _, srv := range servers {
		for _, t := range srv.Tasks {
			c.Unsure = c.Unsure || everyTime(t)
		}
	}
	return c
}

// watched names the bundles as task lists write them.
func (w Watch) watched() string { return "@" + strings.Join(w.Bundles, ", @") }

package ui

import "time"

// SetupServerOption is a server already in the Gorunfile, reached over SSH, which the wizard
// can use.
type SetupServerOption struct{ Name, Address string }

// SetupServerForm is what was typed into the wizard's server form, kept when it is refused.
type SetupServerForm struct{ Name, Address, User, Key, Distro string }

// SetupRunView is the run of the wizard's sample task.
type SetupRunView struct {
	ID         string
	StartedAt  time.Time
	Waiting    bool // started, but the history has no record of it yet
	Finished   bool
	Success    bool
	Failed     int
	TaskFailed bool
	Output     string // what the sample task printed
	Errors     string // its stderr
	Exit       int
	Error      string // why the server couldn't run, such as an SSH failure
}

// SetupPageData is everything the Get started wizard shows.
type SetupPageData struct {
	Flash    string
	FlashBad bool
	Loaded   bool
	NATSOff  bool // runs still work, but other pages don't update live
	Servers  []SetupServerOption
	Form     SetupServerForm
	Server   string // the server the later steps use, or "" before one is picked
	Address  string
	Report   *DoctorReportView // what the SSH check found, once it ran
	Distro   string            // the server's distro setting in the Gorunfile
	// ReadOS is the distribution the check read, such as "Ubuntu 24.04.1 LTS (Debian family)",
	// and ReadID its os-release ID; ReadKnown is set when gorun has a family for it.
	ReadOS    string
	ReadID    string
	ReadKnown bool
	Task      string // the sample task's name
	Run       *SetupRunView
}

// stepState is how far a wizard step is: done, current or todo.
func (d SetupPageData) stepState(n int) string {
	switch n {
	case 1:
		if d.Server != "" {
			return "done"
		}
		return "current"
	case 2:
		switch {
		case d.Server == "":
			return "todo"
		case d.Run != nil || (d.Report != nil && d.Report.State != "failing"):
			return "done"
		}
		return "current"
	default:
		switch {
		case d.Server == "":
			return "todo"
		case d.Run != nil && d.Run.Finished && d.Run.Success:
			return "done"
		}
		return "current"
	}
}

// stepBadgeClass styles a step's number by its state.
func stepBadgeClass(state string) string {
	switch state {
	case "done":
		return "flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-emerald-600 text-xs font-semibold text-white"
	case "current":
		return "flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-accent text-xs font-semibold text-white"
	}
	return "flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-zinc-800 text-xs font-semibold text-zinc-400"
}

// stepCardClass dims a step that can't be done yet.
func stepCardClass(state string) string {
	if state == "todo" {
		return "rounded-2xl border border-zinc-800 bg-zinc-900/20 p-4 opacity-60 sm:p-5"
	}
	return "rounded-2xl border border-zinc-800 bg-zinc-900/40 p-4 sm:p-5"
}

// running reports whether the sample run is still going, so the page keeps refreshing.
func (r *SetupRunView) running() bool {
	return r != nil && !r.Finished
}

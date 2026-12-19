package ui

import (
	"net/url"

	"github.com/a-h/templ"
)

// ScheduleRow is one schedule as the schedules page shows it.
type ScheduleRow struct {
	Name        string
	Description string
	Target      string
	When        string // how it is timed, such as `cron "0 2 * * *"` or `once at 2026-12-01T02:00`
	Zone        string // the time zone the schedule is written in
	Status      string // scheduled, paused, running, next run skipped, finished or not running
	Missed      int    // runs missed while paused, not yet resumed
	NextUTC     string // the next run as an RFC 3339 instant; empty when none is left
	NextText    string // the same instant as UTC text, shown before the time zone script runs
	Paused      bool
	SkipPending bool   // the next run is already set to be skipped
	CanSkip     bool   // a next run exists and is not already skipped
	Finished    bool   // no run is left
	Problem     string // why its target can't run on any server, so every run would fail
}

// SchedulesPageData is what the schedules page shows.
type SchedulesPageData struct {
	Unsaved Unsaved
	Loaded  bool
	Path    string
	Running bool   // whether this web server's scheduler is running
	Error   string // why the last action failed, if it did
	Notice  string // what the last action did, when it worked
	Rows    []ScheduleRow

	// the schedule being edited, if any, and the choices its form offers
	EditingName string
	Edit        EditFields
	Targets     []string
	Files       []FileOption // where a new schedule can be saved
}

// scheduleEditPath opens the schedules page with the named schedule's edit form.
func scheduleEditPath(name string) templ.SafeURL {
	return templ.SafeURL("/schedules?" + url.Values{"edit": {name}}.Encode())
}

package ui

import (
	"net/url"
	"slices"

	"github.com/a-h/templ"
)

// TaskLink is a task and the page that edits it.
type TaskLink struct{ Name, Href string }

// FindingView is one lint finding.
type FindingView struct {
	Severity, Kind, Name, Message string
	Line                          string     // the command line it is about, if any
	Href                          string     // where to fix it, when there is a page for it
	Tasks                         []TaskLink // the tasks it is about, when there are several
}

// LintPageData is everything the Lint page shows.
type LintPageData struct {
	Loaded                  bool
	Path                    string
	Findings                []FindingView
	Errors, Warnings, Notes int
}

// DoctorServerView is a server the Doctor page can check.
type DoctorServerView struct {
	Name, Address string
	Tasks         int
	Checked       bool // ticked in the form
}

// DoctorCheckView is one thing doctor looked at on a server.
type DoctorCheckView struct{ Name, Status, Detail, Fix string }

// DoctorReportView is what doctor found on one server.
type DoctorReportView struct {
	Server, Address, State, Duration string
	Checks                           []DoctorCheckView
}

// DoctorPageData is everything the Doctor page shows.
type DoctorPageData struct {
	Loaded  bool
	Path    string
	Servers []DoctorServerView
	Reports []DoctorReportView
	Ran     bool
	// Findings are the errors and warnings lint has for the Gorunfile.
	Findings []FindingView
	Error    string
}

// ParamView is a value a catalog entry asks for.
type ParamView struct {
	Name, Help string
	Default    string // what its field starts with
	Hint       string // what its field shows while empty
	Required   bool   // it has no default
}

// StarterLink is a starter to begin a task from.
type StarterLink struct{ ID, Title string }

// StarterForm is the Tasks page's form for a task begun from a catalog entry: a few boxes, and the
// task they write, to read and change before it is added.
type StarterForm struct {
	ID, Title, Description string
	Needed, Optional       []ParamView
	Family                 string
	Families               []FamilyOption
	Text                   string // the task as it is in the editor
	Wrote                  string // the task the boxes write, without changes made by hand
	Error                  string
}

// starts reports whether the form is for the entry id; "" is a blank task.
func (f *StarterForm) starts(id string) bool {
	return f == nil && id == "" || f != nil && f.ID == id
}

// among reports whether the form's entry is one of links; the Library has more.
func (f *StarterForm) among(links []StarterLink) bool {
	return slices.ContainsFunc(links, func(l StarterLink) bool { return f.starts(l.ID) })
}

// starterPath opens the add form on a starter, or on a blank task without one.
func starterPath(id, family string) templ.SafeURL {
	q := url.Values{"start": {id}}
	if family != "" {
		q.Set("distro", family)
	}
	return templ.SafeURL("/tasks?" + q.Encode())
}

// CatalogEntryView is one entry of the task catalog.
type CatalogEntryView struct {
	ID, Title, Description string
	Families               string // the distributions it has tasks for
	Params                 []ParamView
	Tasks                  []string // the tasks it adds, with its defaults
	Picked                 bool     // ticked on the New Gorunfile form
	Values                 map[string]string
}

// FamilyOption is a distribution family to pick.
type FamilyOption struct{ Value, Label string }

// CatalogPageData is everything the Task library page shows.
type CatalogPageData struct {
	Family        string // the family the entries are shown and added for
	Families      []FamilyOption
	Loaded        bool
	Path          string
	Entries       []CatalogEntryView
	Files         []FileOption
	Notice, Error string
}

// InitPageData is the guided New Gorunfile form.
type InitPageData struct {
	Flash                           string
	FlashBad                        bool
	Name, Title, Servers, User, Key string
	Distro                          string
	Families                        []FamilyOption
	Entries                         []CatalogEntryView
}

// severityClass colours a finding's severity or a doctor status.
func severityClass(s string) string {
	switch s {
	case "error", "fail", "failing", "FAILING":
		return "text-red-300"
	case "warning", "warn", "warnings":
		return "text-amber-300"
	case "info":
		return "text-zinc-400"
	}
	return "text-emerald-300"
}

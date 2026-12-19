package ui

// FindingView is one lint finding.
type FindingView struct {
	Severity, Kind, Name, Message string
	Line                          string // the command line it is about, if any
	Href                          string // where to fix it, when there is a page for it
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
	Error   string
}

// ParamView is a value a catalog entry asks for.
type ParamView struct{ Name, Help, Default string }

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

package ui

import "time"

// GorunfileVersionsData is the versions page of a stored Gorunfile: its saved versions, newest
// first, and a diff between two of them when one is picked.
type GorunfileVersionsData struct {
	Flash, Name, Title string
	FlashBad, Open     bool
	Versions           []GorunfileVersionRow
	FromID, ToID       int64
	Diff               []GorunfileDiffLine
	CanSwitch          bool
}

// GorunfileVersionRow is one saved version: its time, how it differs from the one before, and the
// links to see it.
type GorunfileVersionRow struct {
	ID             int64
	SavedAt        time.Time
	Added, Removed int
	Newest         bool
	ChangesURL     string
	CompareURL     string
}

// GorunfileDiffLine is one line of a diff: Op is "+" added, "-" removed or " " kept.
type GorunfileDiffLine struct {
	Op, Text string
}

// diffClass styles a diff line by its operation.
func diffClass(op string) string {
	switch op {
	case "+":
		return "bg-emerald-950/50 text-emerald-200"
	case "-":
		return "bg-red-950/50 text-red-200"
	}
	return "text-zinc-400"
}

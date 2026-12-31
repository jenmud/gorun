package ui

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jenmud/gorun/internal/store"
)

// originWords says who started a run and how, e.g. "Started by sam from the web".
func originWords(o *store.Origin) string {
	words := "Started"
	if who := cmp.Or(o.WebUser, o.CIUser, o.Where()); who != "" {
		words += " by " + who
	}
	switch o.Trigger {
	case "":
	case "web":
		words += " from the web"
	case "cli", "tui":
		words += " from a terminal"
	case "schedule":
		words += " on a schedule"
	case "watch":
		words += " by the regular check"
	case "library":
		words += " by a program"
	default:
		words += " from " + o.Trigger
	}
	if o.CI != "" {
		words += " in " + o.CI
	}
	return words
}

// originRow is one line of the origin panel.
type originRow struct {
	Label, Value, Link string
}

// originRows are the lines of the origin panel, skipping what wasn't recorded.
func originRows(o *store.Origin) []originRow {
	if o == nil {
		return nil
	}
	var rows []originRow
	add := func(label, value string) {
		if value != "" {
			rows = append(rows, originRow{Label: label, Value: value})
		}
	}
	add("Web user", o.WebUser)
	user := o.User
	if o.UID != "" && user != "" {
		user += " (uid " + o.UID + ")"
	}
	add("User", user)
	machine := o.Hostname
	if o.OS != "" {
		machine = strings.TrimSpace(machine + " · " + o.OS + "/" + o.Arch)
	}
	if o.PID != 0 {
		machine += " · pid " + strconv.Itoa(o.PID)
	}
	add("Machine", strings.TrimPrefix(machine, " · "))
	add("Started from", o.Trigger)
	add("Browser", o.Client)
	add("SSH from", o.SSHClient)
	add("gorun", o.Version)
	add("Directory", o.WorkDir)
	add("Gorunfile", o.Gorunfile)
	add("Command", strings.Join(o.Command, " "))
	if o.CI != "" {
		ci := o.CI
		if o.CIUser != "" {
			ci += " · started by " + o.CIUser
		}
		rows = append(rows, originRow{Label: "CI", Value: ci, Link: o.CIURL})
	}
	if g := o.Git; g != nil && g.Commit != "" {
		v := g.Commit
		if g.Branch != "" {
			v = g.Branch + " @ " + v
		}
		if g.Dirty {
			v += " (uncommitted changes)"
		}
		add("Git", v)
		add("Repository", g.Remote)
	}
	for _, k := range slices.Sorted(maps.Keys(o.Labels)) {
		add("Label "+k, o.Labels[k])
	}
	return rows
}

// runWhere finishes "Started …" with who and where: "by jen@laptop", or "on laptop" for a
// run saved before gorun recorded who started it.
func runWhere(r RunRow) string {
	if r.Origin.Where() != "" {
		return strings.TrimPrefix(originWords(r.Origin), "Started ")
	}
	if r.Hostname != "" {
		return "on " + r.Hostname
	}
	return ""
}

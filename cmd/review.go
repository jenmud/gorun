package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jenmud/gorun"
)

// reviewButtonY is the screen row of the buttons on the Ready to run? screen.
const reviewButtonY = 4

// reviewButtons are the answers to Ready to run?, with the key for each.
var reviewButtons = []struct {
	key, label string
	style      lipgloss.Style
}{
	{"enter", "▶ Run now", runButtonStyle},
	{"d", "Dry run", runAllButtonStyle},
	{"esc", "Go back", offButtonStyle},
}

// review asks Ready to run? about the picked servers, or says to pick one first.
func (m serverSelectionModel) review() serverSelectionModel {
	if len(m.chosen()) == 0 {
		m.notice = "Nothing is picked yet. Press space to pick a server, or a to pick them all."
		return m
	}
	m.reviewing = true
	return m
}

// reviewKey handles a key on the Ready to run? screen.
func (m serverSelectionModel) reviewKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "enter", "y", "r", "d":
		m.dryRun = key == "d"
		m.confirmed, m.quitting = true, true
		return m, tea.Quit
	case "esc", "q", "n", "left", "h", "backspace":
		m.reviewing = false
	}
	return m, nil
}

// reviewClick presses the button at screen position x, y.
func (m serverSelectionModel) reviewClick(x, y int) (tea.Model, tea.Cmd) {
	if y != reviewButtonY {
		return m, nil
	}
	left := 0
	for _, b := range reviewButtons {
		w := lipgloss.Width(b.style.Render(b.label))
		if x >= left && x < left+w {
			return m.reviewKey(b.key)
		}
		left += w + 2
	}
	return m, nil
}

// reviewView draws what is about to run, and where.
func (m serverSelectionModel) reviewView() string {
	chosen := m.chosen()
	tasks, nameWidth := 0, 0
	unsafe := []string{}
	for _, s := range chosen {
		tasks += len(s.Tasks)
		nameWidth = max(nameWidth, lipgloss.Width(s.Name))
		for _, t := range s.Tasks {
			if t.Rerun == gorun.RerunUnsafe {
				unsafe = append(unsafe, s.Name+" › "+t.Name)
			}
		}
	}

	buttons := []string{}
	for _, b := range reviewButtons {
		buttons = append(buttons, b.style.Render(b.label))
	}
	summary := serverStyle.Render("Ready to run?") + "  " + plural(tasks, "task") + " on " + plural(len(chosen), "server")
	if bundles := m.bundleSummary(); bundles != "" {
		summary += mutedStyle.Render(" · " + bundles)
	}
	lines := []string{
		m.titlePrefix() + mutedStyle.Render(m.title), "",
		summary, "",
		strings.Join(buttons, "  "), "",
		mutedStyle.Render("A dry run logs in and says what would change, and changes nothing."), "",
	}
	if len(unsafe) > 0 {
		lines = append(lines, skipStyle.Render("⚠ May not be safe to run twice: ")+strings.Join(unsafe, ", "), "")
	}

	room := max(m.height-len(lines)-2, 1)
	for i, s := range chosen {
		if i == room-1 && len(chosen) > room {
			lines = append(lines, mutedStyle.Render(fmt.Sprintf("  … and %d more", len(chosen)-i)))
			break
		}
		names := make([]string, 0, len(s.Tasks))
		for _, t := range s.Tasks {
			names = append(names, t.Name)
		}
		lines = append(lines, "  "+okStyle.Render("✓ ")+serverStyle.Render(padRight(s.Name, nameWidth))+mutedStyle.Render("  "+s.Address()+"  "+strings.Join(names, " → ")))
	}
	for i := range lines {
		lines[i] = truncateANSI(lines[i], m.width)
	}
	return strings.Join(append(lines, "", hintLine(m.width, hint{"enter", "run"}, hint{"d", "dry run"}, hint{"esc", "go back"})), "\n")
}

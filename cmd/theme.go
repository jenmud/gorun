package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// The look every screen shares. The colours are mid-tones, readable on dark and light terminals.
var (
	colorAccent = lipgloss.Color("#8B5CF6")
	colorGlow   = lipgloss.Color("#22D3EE") // the far end of a running bar
	colorOK     = lipgloss.Color("#22C55E")
	colorFail   = lipgloss.Color("#EF4444")
	colorSkip   = lipgloss.Color("#F59E0B")
	colorMuted  = lipgloss.Color("#7D8494")
	colorTime   = lipgloss.Color("#38BDF8")
	colorWhite  = lipgloss.Color("#FFFFFF")

	titleStyle       = lipgloss.NewStyle().Bold(true).Foreground(colorWhite).Background(colorAccent).Padding(0, 1)
	serverStyle      = lipgloss.NewStyle().Bold(true)
	mutedStyle       = lipgloss.NewStyle().Foreground(colorMuted)
	timeStyle        = lipgloss.NewStyle().Foreground(colorTime)
	okStyle          = lipgloss.NewStyle().Foreground(colorOK)
	failStyle        = lipgloss.NewStyle().Foreground(colorFail).Bold(true)
	skipStyle        = lipgloss.NewStyle().Foreground(colorSkip)
	headerStyle      = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	cursorStyle      = headerStyle
	borderStyle      = lipgloss.NewStyle().Foreground(colorAccent)
	matchStyle       = lipgloss.NewStyle().Foreground(colorSkip).Bold(true)
	selectedRowStyle = lipgloss.NewStyle().Foreground(colorWhite).Background(lipgloss.Color("#3B2A66")).Bold(true)

	buttonStyle       = lipgloss.NewStyle().Bold(true).Foreground(colorWhite).Padding(0, 2)
	runButtonStyle    = buttonStyle.Background(lipgloss.Color("#15803D"))
	runAllButtonStyle = buttonStyle.Background(colorAccent)
	offButtonStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#D1D5DB")).Background(lipgloss.Color("#374151")).Padding(0, 2)

	outputBoxStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colorMuted).Padding(0, 1)
	failBoxStyle   = outputBoxStyle.BorderForeground(colorFail)
)

// hint is a key and what it does, for the line at the bottom of a screen.
type hint struct{ key, does string }

// helpHint ends every screen's hints: it leads to the keys the line has no room for.
var helpHint = hint{"?", "all keys"}

// hintLine draws hints on one line, the most useful first. The ones that don't fit in width are
// left out, but the last one always shows.
func hintLine(width int, hints ...hint) string {
	const gap = "   "
	draw := func(h hint) string { return headerStyle.Render(h.key) + " " + mutedStyle.Render(h.does) }

	last := draw(hints[len(hints)-1])
	line := ""
	for _, h := range hints[:len(hints)-1] {
		next := line + draw(h) + gap
		if width > 0 && lipgloss.Width(next+last) > width {
			break
		}
		line = next
	}
	return truncateANSI(line+last, width)
}

// searchLine draws the search while it is typed or kept, with what it found.
func searchLine(query string, typing bool, found string) string {
	cursor := ""
	if typing {
		cursor = cursorStyle.Render("▏")
	}
	return cursorStyle.Render("Search ") + query + cursor + mutedStyle.Render("  "+found)
}

// searchHints are the keys that work while a search is typed.
var searchHints = []hint{{"enter", "keep"}, {"esc", "clear"}}

// checkbox draws a tick box for on of total things: all, some or none of them.
func checkbox(on, total int) string {
	switch {
	case on > 0 && on == total:
		return okStyle.Render("[✓]")
	case on > 0:
		return skipStyle.Render("[-]")
	}
	return mutedStyle.Render("[ ]")
}

// foldMark is the marker before something that opens and closes.
func foldMark(open bool) string {
	if open {
		return "▾"
	}
	return "▸"
}

// paneBox draws lines in a box width cells wide with height rows inside, titled on its
// top border. The focused pane's border is highlighted.
func paneBox(title string, lines []string, width, height int, focused bool) []string {
	border, titled := mutedStyle, mutedStyle
	if focused {
		border, titled = borderStyle, headerStyle
	}
	inner := max(width-2, 0)

	title = truncate(title, max(inner-3, 0))
	top := border.Render("╭ ") + titled.Render(title) + " "
	top += border.Render(strings.Repeat("─", max(inner-lipgloss.Width(title)-2, 0)) + "╮")

	box := []string{top}
	for i := range height {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		box = append(box, border.Render("│")+padRight(truncateANSI(line, inner), inner)+border.Render("│"))
	}
	return append(box, border.Render("╰"+strings.Repeat("─", inner)+"╯"))
}

// tableLines draws rows as a two-column table at most width cells wide. A long cell is cut, or
// with wrap, continues on the next line.
func tableLines(keyTitle, valueTitle string, rows [][2]string, width int, wrap bool) []string {
	keyWidth, valueWidth := lipgloss.Width(keyTitle), lipgloss.Width(valueTitle)
	for _, row := range rows {
		keyWidth, valueWidth = max(keyWidth, lipgloss.Width(row[0])), max(valueWidth, lipgloss.Width(row[1]))
	}
	// the borders and padding take 7 cells
	room := max(width-7, 6)
	if keyWidth+valueWidth > room {
		keyWidth = max(min(keyWidth, room/2), room-valueWidth)
		valueWidth = room - keyWidth
	}

	rule := func(left, mid, right string) string {
		return mutedStyle.Render(left + strings.Repeat("─", keyWidth+2) + mid + strings.Repeat("─", valueWidth+2) + right)
	}
	bar := mutedStyle.Render("│")
	draw := func(key, value string, style lipgloss.Style) string {
		return bar + " " + style.Render(padRight(truncateANSI(key, keyWidth), keyWidth)) + " " + bar + " " + padRight(truncateANSI(value, valueWidth), valueWidth) + " " + bar
	}

	lines := []string{rule("╭", "┬", "╮"), draw(keyTitle, headerStyle.Render(valueTitle), headerStyle), rule("├", "┼", "┤")}
	for _, row := range rows {
		keys, values := []string{row[0]}, []string{row[1]}
		if wrap {
			keys, values = wrapText(row[0], keyWidth), wrapText(row[1], valueWidth)
		}
		for i := range max(len(keys), len(values)) {
			key, value := "", ""
			if i < len(keys) {
				key = keys[i]
			}
			if i < len(values) {
				value = values[i]
			}
			lines = append(lines, draw(key, value, serverStyle))
		}
	}
	return append(lines, rule("╰", "┴", "╯"))
}

// padRight fills a styled line with spaces up to width cells.
func padRight(line string, width int) string {
	return line + strings.Repeat(" ", max(width-lipgloss.Width(line), 0))
}

// plural formats a count with a noun, e.g. "1 task" or "3 tasks".
func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// helpSection is a titled part of a help screen, with its keys.
type helpSection struct {
	title string
	keys  []hint
}

// helpLines lays out a help screen: the screen's own keys first, then moving around, which works
// the same on every screen, and the vim keys that do it. tabs is set where there are tabs.
func helpLines(tabs bool, sections ...helpSection) []string {
	moving, vim := helpSection{title: "Moving around"}, helpSection{title: "Prefer vim keys?"}
	for _, row := range keysHelp {
		if row.tabs && !tabs {
			continue
		}
		moving.keys = append(moving.keys, hint{row.plain, row.does})
		if row.vim != row.plain {
			vim.keys = append(vim.keys, hint{row.vim, "same as " + row.plain})
		}
	}

	lines := []string{}
	for _, section := range append(sections, moving, vim) {
		lines = append(lines, headerStyle.Render(section.title))
		for _, k := range section.keys {
			lines = append(lines, "  "+serverStyle.Render(fmt.Sprintf("%-20s", k.key))+" "+mutedStyle.Render(k.does))
		}
		lines = append(lines, "")
	}
	return lines
}

package main

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/envvars"
)

// treeNode is one entry of a list shown in the tree TUI. Children are either
// given up front or loaded the first time the node is expanded, so trees that
// fan out (like the task dependency DAG) are only built as far as they are opened.
type treeNode struct {
	label     string
	detail    string // shown muted after the label
	detailSep string // defaults to " — "; use " " for a label that reads as a sentence
	task      *taskDetail
	children  []*treeNode
	load      func() []*treeNode
	expanded  bool
}

// hasChildren reports whether the node can be expanded.
func (n *treeNode) hasChildren() bool {
	return len(n.children) > 0 || n.load != nil
}

// expand builds the node's children the first time it is opened.
func (n *treeNode) expand() {
	if n.load != nil {
		n.children = n.load()
		n.load = nil
	}
	n.expanded = len(n.children) > 0
}

// treeRow is a visible line of the tree.
type treeRow struct {
	node   *treeNode
	depth  int
	prefix string // tree guides drawn before the node
	parent int    // row index of the parent, -1 for top-level nodes
}

// treeModel is a collapsible tree viewer for the --list-* flags.
type treeModel struct {
	title        string
	kind         string
	roots        []*treeNode
	rows         []treeRow
	cursor       int
	offset       int
	detailOffset int
	detailCursor int
	width        int
	height       int
	detailFocus  bool

	// embedded is set when the tree is a tab of the server picker, where esc and q
	// go back to the servers instead of quitting, and the selected task is shown beside it
	embedded bool

	// checkbox draws a checkbox before nodes it reports on, for the picker's bundles
	checkbox func(*treeNode) (checked, ok bool)

	// query filters the tree to the nodes whose label or detail contains it, ignoring case. The
	// ancestors of each match are shown, so a match is always in its place. filtering is set
	// while the query is being typed, and keep is the nodes shown, or nil when there is no query.
	query     string
	filtering bool
	keep      map[*treeNode]bool

	chord keyChord // on its own: the first key of gg, until the second arrives
}

// newTreeModel returns the tree browser for nodes.
func newTreeModel(title, kind string, roots []*treeNode) treeModel {
	m := treeModel{title: title, kind: kind, roots: roots, width: 80, height: 24}
	m.rebuild()
	return m
}

// rebuild flattens the expanded parts of the tree into rows. With a query, only the matching
// nodes and their ancestors are rows, and the ancestors are open.
func (m *treeModel) rebuild() {
	m.rows = m.rows[:0]
	m.keep = nil
	if m.query != "" {
		m.keep = m.matchSet()
	}
	var walk func(nodes []*treeNode, depth int, prefix string, parent int)
	walk = func(nodes []*treeNode, depth int, prefix string, parent int) {
		shown := 0
		for _, n := range nodes {
			if m.keep == nil || m.keep[n] {
				shown++
			}
		}
		i := 0
		for _, n := range nodes {
			if m.keep != nil && !m.keep[n] {
				continue
			}
			last := i == shown-1
			i++
			guide, childPrefix := "", ""
			if depth == 0 {
				childPrefix = "  " // shift the subtree in from the top-level entries
			} else {
				guide, childPrefix = prefix+"├── ", prefix+"│   "
				if last {
					guide, childPrefix = prefix+"└── ", prefix+"    "
				}
			}
			m.rows = append(m.rows, treeRow{node: n, depth: depth, prefix: guide, parent: parent})
			if n.expanded || (m.keep != nil && m.hasKeptChild(n)) {
				walk(n.children, depth+1, childPrefix, len(m.rows)-1)
			}
		}
	}
	walk(m.roots, 0, "", -1)
	m.cursor = max(0, min(m.cursor, len(m.rows)-1))
}

// matchSet returns the nodes a query shows: those whose label or detail matches, and every
// node with a shown descendant.
func (m treeModel) matchSet() map[*treeNode]bool {
	keep := map[*treeNode]bool{}
	q := strings.ToLower(m.query)
	var visit func(nodes []*treeNode) bool
	visit = func(nodes []*treeNode) bool {
		any := false
		for _, n := range nodes {
			self := strings.Contains(strings.ToLower(nodeText(n)), q)
			if childHit := visit(n.children); self || childHit {
				keep[n] = true
				any = true
			}
		}
		return any
	}
	visit(m.roots)
	return keep
}

// nodeText is the text a query searches for a node: its label and detail, and for a task, its
// description, copies, check, verify and command as far as they are loaded.
func nodeText(n *treeNode) string {
	parts := []string{n.label, n.detail}
	if t := n.task; t != nil {
		parts = append(parts, t.description, t.details, t.check, t.verify, t.command, strings.Join(t.copies, " "))
	}
	return strings.Join(parts, " ")
}

// hasKeptChild reports whether a shown node has a shown child, so the query opens it.
func (m treeModel) hasKeptChild(n *treeNode) bool {
	for _, c := range n.children {
		if m.keep[c] {
			return true
		}
	}
	return false
}

// matchCount is how many top-level entries the query shows, and how many there are.
func (m treeModel) matchCount() (shown, total int) {
	total = len(m.roots)
	for _, r := range m.roots {
		if m.keep == nil || m.keep[r] {
			shown++
		}
	}
	return shown, total
}

// setQuery changes the query, and shows the first match of the new filter.
func (m *treeModel) setQuery(q string) {
	m.query = q
	m.offset, m.cursor = 0, 0
	m.rebuild()
}

// filterLine is the search as it is shown above the tree, with how many entries it shows. It is ""
// when there is no search.
func (m treeModel) filterLine() string {
	if m.query == "" && !m.filtering {
		return ""
	}
	shown, total := m.matchCount()
	return " " + searchLine(m.query, m.filtering, fmt.Sprintf("%d of %d", shown, total))
}

// Init has nothing to load.
func (m treeModel) Init() tea.Cmd { return nil }

// treeListTop is the screen row of the first row of the picker's Tasks tab, under the title, the
// search and the pane's border.
const treeListTop = 3

// pageSize is how many rows fit between the header and the footer.
func (m treeModel) pageSize() int {
	if m.embedded {
		return max(1, m.height-treeListTop-3)
	}
	return max(1, m.height-4)
}

// wrapText breaks s into lines of at most width cells, on word boundaries, keeping its line breaks.
func wrapText(s string, width int) []string {
	return strings.Split(ansi.Wrap(s, max(width, 1), ""), "\n")
}

// Update handles key presses and the mouse wheel.
func (m treeModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	oldCursor := m.cursor
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.cursor--
		case tea.MouseWheelDown:
			m.cursor++
		}

	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		if m.filtering {
			var query string
			query, m.filtering = editQuery(m.query, msg)
			m.setQuery(query)
			return m, nil
		}
		// on its own (gorun list), the tree reads vim keys itself; in the picker, the picker does
		if !m.embedded {
			act, consumed := m.chord.nav(key)
			if consumed {
				if key = keyFor(act); key == "" {
					return m, nil // the first key of gg, or one for panes, tabs or help
				}
			}
		}
		switch key {
		case "/":
			// from the details, / goes back to the tree to search it
			m.detailFocus, m.filtering = false, true
			return m, nil
		case "esc", "q":
			if key == "esc" && m.query != "" {
				m.setQuery("")
				return m, nil
			}
			return m, tea.Quit
		case "tab":
			m.detailFocus = m.embedded && !m.detailFocus
			m.keepDetailCursorVisible()
			return m, nil
		}
		if m.detailFocus {
			m.detailKey(key)
			return m, nil
		}
		m.treeKey(key)
	}
	m.cursor = max(0, min(m.cursor, len(m.rows)-1))
	if m.cursor != oldCursor {
		m.detailOffset = 0
		m.detailCursor = 0
	}

	// keep the cursor on screen
	page := m.pageSize()
	m.offset = max(min(m.offset, m.cursor), m.cursor-page+1)
	m.offset = max(0, min(m.offset, len(m.rows)-page))
	return m, nil
}

// pageKeys is how far a paging key moves on a page of n rows.
func pageKeys(key string, n int) (delta int, ok bool) {
	switch key {
	case "pgup":
		return -n, true
	case "pgdown":
		return n, true
	case "ctrl+u":
		return -max(n/2, 1), true
	case "ctrl+d":
		return max(n/2, 1), true
	}
	return 0, false
}

// detailKey handles a key in the picker's task details: it moves between the sections, and opens,
// closes and scrolls them.
func (m *treeModel) detailKey(key string) {
	var d *taskDetail
	if n := m.current(); n != nil {
		d = n.task
	}
	switch key {
	case "up", "down":
		m.detailCursor++
		if key == "up" {
			m.detailCursor -= 2
		}
		m.detailCursor = max(0, min(m.detailCursor, int(taskSectionCount)-1))
		m.keepDetailCursorVisible()
	case "home":
		m.detailOffset = 0
	case "end":
		m.detailOffset = m.maxDetailOffset()
	case "left":
		if d == nil || !d.isExpanded(m.detailCursor) {
			m.detailFocus = false
			break
		}
		d.toggle(taskSectionAt(m.detailCursor))
	case "enter", "space", "right":
		if d != nil {
			d.toggle(taskSectionAt(m.detailCursor))
			m.keepDetailCursorVisible()
		}
	default:
		delta, _ := pageKeys(key, m.pageSize())
		m.detailOffset += delta
	}
	m.detailOffset = max(0, min(m.detailOffset, m.maxDetailOffset()))
}

// treeKey handles a key in the tree: it moves the cursor, and opens and closes entries.
func (m *treeModel) treeKey(key string) {
	n := m.current()
	if n == nil {
		return
	}
	switch key {
	case "up":
		m.cursor--
	case "down":
		m.cursor++
	case "home":
		m.cursor = 0
	case "end":
		m.cursor = len(m.rows) - 1
	case "enter", "space":
		if n.expanded {
			n.expanded = false
		} else {
			n.expand()
		}
	case "right":
		if n.expanded {
			m.cursor++ // step into the first child
		} else {
			n.expand()
		}
	case "left":
		if n.expanded {
			n.expanded = false
		} else {
			m.cursor = max(0, m.rows[m.cursor].parent)
		}
	case "e":
		expandAll([]*treeNode{n})
	case "E":
		expandAll(m.roots)
	case "c":
		collapseAll([]*treeNode{n})
	case "C":
		// keep the cursor on its top-level entry
		for m.rows[m.cursor].parent >= 0 {
			m.cursor = m.rows[m.cursor].parent
		}
		collapseAll(m.roots)
	default:
		delta, _ := pageKeys(key, m.pageSize())
		m.cursor += delta
		return
	}
	m.rebuild()
}

// taskSectionAt returns the detail section on the given line of the task pane.
func taskSectionAt(i int) taskSection {
	return [...]taskSection{
		taskSectionCommand,
		taskSectionCopies,
		taskSectionCheck,
		taskSectionVerify,
		taskSectionExecution,
		taskSectionEnvVars,
		taskSectionConfigVars,
		taskSectionTaskVars,
	}[max(0, min(i, int(taskSectionCount)-1))]
}

// isExpanded reports whether a section of the task pane is open.
func (d *taskDetail) isExpanded(i int) bool {
	return d.expanded&taskSections(taskSectionAt(i)) != 0
}

// keepDetailCursorVisible scrolls the task pane so the section under its cursor stays in view, with
// as much of what it shows as fits.
func (m *treeModel) keepDetailCursorVisible() {
	lines := m.taskDetailLines(max(m.width-m.width/2-4, 1))
	n := m.current()
	if n == nil || n.task == nil {
		return
	}
	row, end := n.task.sectionRows[m.detailCursor], len(lines)
	if m.detailCursor+1 < int(taskSectionCount) {
		end = n.task.sectionRows[m.detailCursor+1]
	}
	m.detailOffset = min(row, max(m.detailOffset, end-m.pageSize()))
}

// editorFinishedMsg reports that the editor opened on a command file has closed.
type editorFinishedMsg struct {
	err error
}

// editCurrentCommandFile opens the selected task's command file in the editor.
func (m treeModel) editCurrentCommandFile() (tea.Cmd, bool) {
	n := m.current()
	if n == nil || n.task == nil || n.task.commandFile == "" {
		return nil, false
	}

	cmd := taskEditorCommand(envvars.Get("EDITOR"), n.task.commandFile)
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorFinishedMsg{err: err} }), true
}

// taskEditorCommand returns the command that opens file in the editor named by editorValue, or in vi.
func taskEditorCommand(editorValue, file string) *exec.Cmd {
	editor := strings.Fields(editorValue)
	if len(editor) == 0 {
		editor = []string{"vi"}
	}
	args := append(editor[1:], file)
	return exec.Command(editor[0], args...)
}

// maxExpandRows caps how many rows expandAll opens. A task dependency DAG
// repeats shared subtrees under every parent, so fully expanding a big one can
// produce millions of rows.
const maxExpandRows = 20000

// expandAll expands nodes and all their descendants, breadth first, until
// maxExpandRows rows have been opened.
func expandAll(nodes []*treeNode) {
	budget := maxExpandRows
	queue := slices.Clone(nodes)
	for len(queue) > 0 && budget > 0 {
		n := queue[0]
		queue = queue[1:]
		if !n.hasChildren() {
			continue
		}
		n.expand()
		budget -= len(n.children)
		queue = append(queue, n.children...)
	}
}

// collapseAll collapses nodes and every descendant that has been loaded, so
// expanding one again shows just its children.
func collapseAll(nodes []*treeNode) {
	for _, n := range nodes {
		n.expanded = false
		collapseAll(n.children)
	}
}

// current returns the node under the cursor.
func (m treeModel) current() *treeNode {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return nil
	}
	return m.rows[m.cursor].node
}

// View draws the tree, with the selected task's details beside it on the picker's Tasks tab.
func (m treeModel) View() tea.View {
	var v tea.View
	v.AltScreen = true
	if m.embedded {
		v.SetContent(m.taskView())
		return v
	}
	lines := append([]string{titleStyle.Render("gorun") + " " + mutedStyle.Render(m.title+" · "+m.kind), m.filterLine()}, m.rowLines(m.width)...)
	v.SetContent(strings.Join(append(lines, "", m.hints()), "\n"))
	return v
}

// rowLines draws the rows on screen, padded to a full page. Only the visible rows are drawn, so
// big lists stay responsive.
func (m treeModel) rowLines(width int) []string {
	lines := make([]string, m.pageSize())
	for i := range lines {
		if m.offset+i < len(m.rows) {
			lines[i] = m.renderRow(m.offset+i, width)
		}
	}
	return lines
}

// hints is the line of keys under the tree.
func (m treeModel) hints() string {
	hints := []hint{{"↑↓", "move"}, {"→", "open"}, {"←", "close"}}
	switch {
	case m.filtering:
		hints = searchHints
	case !m.embedded:
		hints = append(hints, hint{"/", "search"}, hint{"E", "open all"}, hint{"C", "close all"}, hint{"q", "quit"})
	case m.detailFocus:
		hints = []hint{{"↑↓", "move"}, {"enter", "open/close"}, {"tab", "back to the list"}, {"ctrl+e", "edit its file"}, {"esc", "back to servers"}, helpHint}
	default:
		if m.checkbox != nil {
			hints = append([]hint{{"space", "check a bundle"}}, hints...)
		}
		hints = append(hints, hint{"tab", "details"}, hint{"/", "search"}, hint{"esc", "back to servers"}, helpHint)
	}
	return hintLine(m.width, hints...)
}

// taskView draws the Tasks tab: the tree on the left and the selected task on the right.
func (m treeModel) taskView() string {
	leftWidth := max(m.width/2, 2)
	rightWidth := max(m.width-leftWidth, 2)
	height := m.pageSize()

	details := m.taskDetailLines(max(rightWidth-4, 1))
	details = details[min(max(m.detailOffset, 0), max(0, len(details)-height)):]
	name := "Details"
	if n := m.current(); n != nil {
		name = "Task · " + n.label
		if strings.HasPrefix(n.label, gorun.BundlePrefix) {
			name = "Bundle · " + n.label
		}
	}
	left := paneBox("Tasks", m.rowLines(leftWidth-2), leftWidth, height, !m.detailFocus)
	right := paneBox(name, details, rightWidth, height, m.detailFocus)

	lines := []string{titleStyle.Render("gorun") + " " + mutedStyle.Render(m.title+" · tasks"), m.filterLine()}
	for i := range left {
		lines = append(lines, left[i]+right[i])
	}
	return strings.Join(append(lines, "", m.hints()), "\n")
}

// taskDetailLines renders the selected task's details, width cells wide.
func (m treeModel) taskDetailLines(width int) []string {
	n := m.current()
	if n == nil || n.task == nil && !strings.HasPrefix(n.label, gorun.BundlePrefix) {
		return []string{"", mutedStyle.Render("  Move to a task to see what it runs.")}
	}
	if n.task == nil {
		text := "A bundle is a ready-made list of tasks. Press space to check it, then go to Servers and pick where: they run its tasks, in this order, instead of their own."
		if n.detail != "" {
			text = n.detail + ".\n\n" + text
		}
		lines := append([]string{""}, wrapText(text, width-2)...)
		lines = append(append(lines, ""), bundleTaskLines(n, 0)...)
		for i := range lines {
			lines[i] = "  " + lines[i]
		}
		return lines
	}
	return n.task.lines(width, m.detailCursor, m.detailFocus)
}

// bundleTaskLines lists the tasks a bundle's node holds, with those of the bundles in it under them.
func bundleTaskLines(n *treeNode, depth int) []string {
	if n.load != nil {
		n.children, n.load = n.load(), nil
	}
	lines := []string{}
	for _, c := range n.children {
		if c.label == expandsTo {
			continue
		}
		line := strings.Repeat("  ", depth) + mutedStyle.Render("• ") + c.label
		if c.detail != "" {
			line += mutedStyle.Render("  " + c.detail)
		}
		lines = append(lines, line)
		if strings.HasPrefix(c.label, gorun.BundlePrefix) {
			lines = append(lines, bundleTaskLines(c, depth+1)...)
		}
	}
	return lines
}

// expandsTo labels the line listing every task a bundle of bundles comes to.
const expandsTo = "→"

// maxDetailOffset is how far the task pane can scroll.
func (m treeModel) maxDetailOffset() int {
	rightWidth := max(m.width-m.width/2, 2)
	lines := m.taskDetailLines(max(rightWidth-4, 1))
	return max(0, len(lines)-m.pageSize())
}

// taskDetail is what the task pane shows for one task.
type taskDetail struct {
	description   string
	details       string
	execution     [][2]string
	check, verify string   // the task's check (with its copy comparison) and verify; "" for none
	copies        []string // what the task copies to the server before its command, one per copy
	command       string
	commandSource string
	commandFile   string
	commandLoaded bool
	envVars       map[string]string
	configVars    map[string]any
	taskVars      map[string]any
	expanded      taskSections
	sectionRows   [taskSectionCount]int
	renderedWidth int
	renderedState taskSections
	renderedLines []string
}

// taskSections is the set of open sections of the task pane.
type taskSections uint8

// taskSection is one foldable section of the task pane.
type taskSection taskSections

const (
	taskSectionCommand taskSection = 1 << iota
	taskSectionExecution
	taskSectionEnvVars
	taskSectionConfigVars
	taskSectionTaskVars
	taskSectionCheck
	taskSectionVerify
	taskSectionCopies
)

const taskSectionCount = 8

// newTaskDetail gathers what the task pane shows for task.
func newTaskDetail(cfg *gorun.Config, task gorun.Task) *taskDetail {
	d := &taskDetail{
		description:   task.Description,
		details:       task.Details,
		execution:     taskExecutionOptions(task),
		check:         task.PerDistribution(taskCheckText),
		verify:        task.PerDistribution(func(t gorun.Task) string { return t.Verify }),
		copies:        task.CopySummaries(),
		commandSource: "none",
		commandLoaded: true,
		expanded:      taskSections(taskSectionCommand), // what it runs matters most
		envVars:       map[string]string{},
		configVars:    maps.Clone(cfg.Vars),
		taskVars:      maps.Clone(task.Vars),
	}
	for key, value := range cfg.EnvVars {
		d.envVars[strings.ToUpper(key)] = value
	}
	for key, value := range task.EnvVars {
		d.envVars[strings.ToUpper(key)] = value
	}

	switch {
	case task.HasVariants():
		d.commandSource, d.command = "per distribution", task.PerDistribution(commandText)
	case task.Cmd != "":
		d.commandSource, d.command = "cmd", task.Cmd
	case task.CmdFile != "":
		d.commandSource = "cmd_file · " + task.CmdFile
		d.commandFile = task.CmdFile
		d.commandLoaded = false
	default:
		d.command = "(no command configured; this task may only copy files)"
	}
	return d
}

// commandText is a task's command for the task pane: its cmd, or the cmd_file it runs.
func commandText(t gorun.Task) string {
	if t.CmdFile != "" {
		return "cmd_file " + t.CmdFile
	}
	return t.Cmd
}

// taskExecutionOptions lists a task's execution settings: timeout, retries, shell, sudo and so on.
func taskExecutionOptions(task gorun.Task) [][2]string {
	timeout := task.TimeoutDuration().String()
	if task.Timeout <= 0 {
		timeout += " (default)"
	}
	retryDelay := task.RetryDelayDuration().String()
	if task.RetryDelay == nil {
		retryDelay += " (default)"
	}
	rerun := task.Rerun
	if rerun == "" {
		rerun = "not specified"
	}
	shell := task.Shell
	if shell == "" {
		shell = "default"
	}
	logLevel := task.LogLevel
	if logLevel == "" {
		logLevel = "inherit"
	}
	dependsOn := strings.Join(task.DependsOn, ", ")
	if dependsOn == "" {
		dependsOn = "none"
	}
	copies := len(task.Copy) + len(task.Copies) + len(task.Upload) + len(task.Files)

	return [][2]string{
		{"Timeout", timeout},
		{"Retries", fmt.Sprintf("%d extra · %s", task.Retries, plural(task.Attempts(), "attempt"))},
		{"Retry delay", retryDelay},
		{"Rerun", rerun},
		{"Retry unsafe", yesNo(task.RetryUnsafe)},
		{"Shell", shell},
		{"Sudo", yesNo(task.Sudo)},
		{"Local only", yesNo(task.Local)},
		{"Log level", logLevel},
		{"Depends on", dependsOn},
		{"File copies", fmt.Sprint(copies)},
		{"Check", cmp.Or(task.Check, "none")},
		{"Check copies", yesNo(task.CheckCopies)},
		{"Verify", cmp.Or(task.Verify, "none")},
		{"Templates", templatesLabel(task.Raw)},
	}
}

// yesNo is "yes" or "no".
func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

// loadCommand reads the task's command file for the task pane, the first time it is shown.
func (d *taskDetail) loadCommand() {
	if d.commandLoaded {
		return
	}
	d.commandLoaded = true
	content, err := os.ReadFile(d.commandFile)
	if err != nil {
		d.command = fmt.Sprintf("unable to read %s: %v", d.commandFile, err)
		return
	}
	d.command = string(content)
}

// toggle opens or closes the node under the cursor.
func (d *taskDetail) toggle(section taskSection) {
	d.expanded ^= taskSections(section)
	d.renderedLines = nil
}

// section is one part of the task pane: its heading, and what it shows when open.
func (d *taskDetail) section(section taskSection, width int) (heading string, content func() []string) {
	text := func(text, about string) func() []string {
		return func() []string {
			lines := wrapText(text, width)
			if about != "" {
				lines = append(lines, mutedStyle.Render(about))
			}
			return lines
		}
	}
	// a check, verify or copy names itself in the heading, so it shows even when closed
	step := func(label, command, about, none string) (string, func() []string) {
		if command == "" {
			return label + " · none", text(none, "")
		}
		return label + " · " + firstLine(command), text(command, about)
	}
	vars := func(vars map[string]any) func() []string {
		if len(vars) == 0 {
			return text("(none configured)", "")
		}
		return text(strings.Join(varsTableLines(vars), "\n"), "")
	}

	switch section {
	case taskSectionCommand:
		return "Command · " + d.commandSource, func() []string {
			d.loadCommand()
			return wrapText(expandCommandPreview(d.command, d.envVars), width)
		}
	case taskSectionCopies:
		copies := strings.Join(d.copies, "\n")
		heading, content := step("Copies", copies, "copied to the server before the command runs, as the login user", "(the task copies no files)")
		if len(d.copies) > 1 {
			heading = fmt.Sprintf("Copies · %d", len(d.copies))
		}
		return heading, content
	case taskSectionCheck:
		return step("Check", d.check, "runs first: exit 0 means nothing to do, so the task is skipped as unchanged", "(none: the task always runs)")
	case taskSectionVerify:
		return step("Verify", d.verify, "runs after the command: a non-zero exit fails the task", "(none)")
	case taskSectionExecution:
		return "Execution settings", func() []string { return tableLines("SETTING", "VALUE", d.execution, width, true) }
	case taskSectionEnvVars:
		return fmt.Sprintf("Env vars · config + task (%d)", len(d.envVars)), func() []string {
			if len(d.envVars) == 0 {
				return []string{"(none configured)"}
			}
			rows := [][2]string{}
			for _, key := range slices.Sorted(maps.Keys(d.envVars)) {
				rows = append(rows, [2]string{key, d.envVars[key]})
			}
			return tableLines("NAME", "VALUE", rows, width, true)
		}
	case taskSectionConfigVars:
		return fmt.Sprintf("Config vars · server templates (%d)", len(d.configVars)), vars(d.configVars)
	}
	return fmt.Sprintf("Task vars (%d)", len(d.taskVars)), vars(d.taskVars)
}

// lines renders the task pane, width cells wide, with the cursor on a section when it is focused.
func (d *taskDetail) lines(width, cursor int, focused bool) []string {
	if d.renderedLines == nil || d.renderedWidth != width || d.renderedState != d.expanded {
		inner := max(width-4, 1)
		lines := []string{""}
		block := func(style lipgloss.Style, text string) {
			if text == "" {
				return
			}
			for _, line := range wrapText(text, inner) {
				lines = append(lines, "  "+style.Render(line))
			}
			lines = append(lines, "")
		}
		block(serverStyle, d.description)
		block(mutedStyle, d.details)

		for i := range int(taskSectionCount) {
			d.sectionRows[i] = len(lines)
			heading, content := d.section(taskSectionAt(i), inner)
			lines = append(lines, truncateANSI("  "+headerStyle.Render(foldMark(d.isExpanded(i))+" "+heading), max(width, 1)))
			if d.isExpanded(i) {
				for _, line := range content() {
					lines = append(lines, "    "+line)
				}
				lines = append(lines, "")
			}
		}
		d.renderedWidth, d.renderedState, d.renderedLines = width, d.expanded, lines
	}

	lines := slices.Clone(d.renderedLines)
	if focused && cursor >= 0 && cursor < len(d.sectionRows) {
		row := d.sectionRows[cursor]
		line := cursorStyle.Render("▶ ") + strings.TrimPrefix(lines[row], "  ")
		lines[row] = highlightSelectedRow(line, width)
	}
	return lines
}

// expandCommandPreview returns command with its ${NAME} references to envVars filled in.
func expandCommandPreview(command string, envVars map[string]string) string {
	var out strings.Builder
	for i := 0; i < len(command); {
		if i+1 < len(command) && command[i] == '$' && command[i+1] == '{' && (i == 0 || command[i-1] != '$' && command[i-1] != '\\') {
			if end := strings.IndexByte(command[i+2:], '}'); end >= 0 {
				end += i + 2
				name := command[i+2 : end]
				if value, ok := envVars[strings.ToUpper(name)]; ok {
					out.WriteString(value)
				} else {
					out.WriteString(command[i : end+1])
				}
				i = end + 1
				continue
			}
		}
		out.WriteByte(command[i])
		i++
	}
	return out.String()
}

// renderRow renders row i of the tree, at most width cells wide.
func (m treeModel) renderRow(i, width int) string {
	row := m.rows[i]
	n := row.node

	marker := "  "
	if n.hasChildren() {
		marker = foldMark(n.expanded) + " "
	}

	labelStyle := lipgloss.NewStyle()
	switch {
	case i == m.cursor:
		labelStyle = cursorStyle
	case row.depth == 0:
		labelStyle = serverStyle
	}
	label := highlightQuery(n.label, m.query, labelStyle)
	if n.detail != "" {
		sep := n.detailSep
		if sep == "" {
			sep = " — "
		}
		label += mutedStyle.Render(sep) + highlightQuery(n.detail, m.query, mutedStyle)
	}

	pointer := "  "
	if i == m.cursor {
		pointer = cursorStyle.Render("▶ ")
		marker = cursorStyle.Render(marker)
	}

	check := ""
	if m.checkbox != nil && row.depth == 0 {
		if checked, ok := m.checkbox(n); ok {
			check = checkbox(0, 1) + " "
			if checked {
				check = checkbox(1, 1) + " "
			}
		}
	}

	line := pointer + check + mutedStyle.Render(row.prefix) + marker + label
	line = truncateANSI(line, width)
	if i == m.cursor && !m.detailFocus {
		line = highlightSelectedRow(line, width)
	}
	return line
}

// truncateANSI cuts a styled line to width cells so it never wraps.
func truncateANSI(s string, width int) string {
	if width <= 0 {
		return s
	}
	return ansi.Truncate(s, width, "…")
}

// runTreeTUI shows roots in the collapsible tree viewer until the user quits.
func runTreeTUI(title, kind string, roots []*treeNode) error {
	defer drainTerminalInput()
	p := tea.NewProgram(newTreeModel(title, kind, roots), tea.WithEnvironment(append(os.Environ(), "SSH_TTY=1")))
	_, err := p.Run()
	return err
}

// taskTreeNodes builds the gorun list tasks tree: tasks without dependencies at the
// top, each expanding to the tasks that depend on it.
func taskTreeNodes(cfg *gorun.Config, shown map[string]bool) []*treeNode {
	roots, children := taskDependents(cfg, shown)
	return taskNodes(cfg, roots, children, map[string]*taskDetail{})
}

// taskNodes makes a node for each of the named tasks, expanding to the tasks that depend on it.
// details holds the task panes made so far, shared by every node of the same task.
func taskNodes(cfg *gorun.Config, names []string, children map[string][]string, details map[string]*taskDetail) []*treeNode {
	nodes := make([]*treeNode, 0, len(names))
	for _, name := range names {
		if details[name] == nil {
			details[name] = newTaskDetail(cfg, cfg.Tasks[name])
		}
		n := &treeNode{label: name, detail: strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(taskLabel(cfg, name), name), " — ")), task: details[name]}
		if n.detail == name {
			n.detail = "" // a description that only repeats the name adds nothing
		}
		if strings.HasPrefix(n.detail, "(") {
			n.detailSep = " "
		}
		if kids := children[name]; len(kids) > 0 {
			n.load = func() []*treeNode { return taskNodes(cfg, kids, children, details) }
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// pickerTaskNodes lists what the picker's Tasks tab shows: the bundles, then every task once, by
// name, expanding to the tasks that depend on it.
func pickerTaskNodes(cfg *gorun.Config) (bundles, tasks []*treeNode) {
	details := map[string]*taskDetail{}
	_, children := taskDependents(cfg, nil)
	tasks = taskNodes(cfg, slices.Sorted(maps.Keys(cfg.Tasks)), children, details)
	return bundleNodes(cfg, details), tasks
}

// serverTreeNodes builds the gorun list servers tree: each server expands to its
// groups, tags and task pipeline.
func serverTreeNodes(servers map[string]gorun.Server) []*treeNode {
	nodes := make([]*treeNode, 0, len(servers))
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		server := servers[name]
		n := &treeNode{label: server.Name, detail: fmt.Sprintf("%s · %d tasks", server.Address(), len(server.Tasks))}
		if len(server.Groups) > 0 {
			n.children = append(n.children, &treeNode{label: "groups:", detail: strings.Join(server.Groups, ", "), detailSep: " "})
		}
		if len(server.Tags) > 0 {
			n.children = append(n.children, &treeNode{label: "tags:", detail: strings.Join(server.Tags, ", "), detailSep: " "})
		}
		for _, t := range server.Tasks {
			n.children = append(n.children, &treeNode{label: serverTaskLabel(t), detail: t.Description})
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// tagTreeNodes builds the gorun list tags tree: each tag expands to its servers.
func tagTreeNodes(cfg *gorun.Config, servers []gorun.Server, filtered bool) []*treeNode {
	return memberTreeNodes(tagMembers(cfg, servers, filtered), servers)
}

// groupTreeNodes builds the gorun list groups tree: each group expands to its servers.
func groupTreeNodes(cfg *gorun.Config, servers []gorun.Server, filtered bool) []*treeNode {
	return memberTreeNodes(groupMembers(cfg, servers, filtered), servers)
}

// memberTreeNodes makes a node for each group or tag, expanding to the servers it names.
func memberTreeNodes(members map[string][]string, servers []gorun.Server) []*treeNode {
	addresses := make(map[string]string, len(servers))
	for _, s := range servers {
		addresses[s.Name] = s.Address()
	}

	nodes := make([]*treeNode, 0, len(members))
	for _, label := range slices.Sorted(maps.Keys(members)) {
		n := &treeNode{label: label, detail: "no servers"}
		if names := members[label]; len(names) > 0 {
			n.detail = plural(len(names), "server")
			for _, name := range names {
				n.children = append(n.children, &treeNode{label: name, detail: addresses[name]})
			}
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// bundleTreeNodes builds the gorun list bundles tree: each bundle expands to its
// tasks, with included bundles expandable in turn, then the task names it
// expands to when it includes other bundles.
func bundleTreeNodes(cfg *gorun.Config) []*treeNode {
	return bundleNodes(cfg, map[string]*taskDetail{})
}

// bundleNodes is bundleTreeNodes with the task panes made so far.
func bundleNodes(cfg *gorun.Config, details map[string]*taskDetail) []*treeNode {
	var entries func(refs []string) []*treeNode
	entries = func(refs []string) []*treeNode {
		nodes := make([]*treeNode, 0, len(refs))
		for _, ref := range refs {
			n := &treeNode{label: ref}
			if task, ok := cfg.Tasks[ref]; ok {
				if details[ref] == nil {
					details[ref] = newTaskDetail(cfg, task)
				}
				n.detail, n.task = task.Description, details[ref]
			}
			// Load rejects cyclic and unknown bundles, so this terminates
			if name, ok := strings.CutPrefix(ref, gorun.BundlePrefix); ok {
				n.detail = cfg.Bundles[name].Description
				tasks := cfg.Bundles[name].Tasks
				n.load = func() []*treeNode { return entries(tasks) }
			}
			nodes = append(nodes, n)
		}
		return nodes
	}

	nodes := make([]*treeNode, 0, len(cfg.Bundles))
	for _, name := range slices.Sorted(maps.Keys(cfg.Bundles)) {
		bundle := cfg.Bundles[name]
		n := &treeNode{label: gorun.BundlePrefix + name, detail: bundle.Description, children: entries(bundle.Tasks)}

		nested := slices.ContainsFunc(bundle.Tasks, func(ref string) bool {
			return strings.HasPrefix(ref, gorun.BundlePrefix)
		})
		if nested {
			if names, err := cfg.ExpandTaskRefs(gorun.BundlePrefix + name); err == nil {
				n.children = append(n.children, &treeNode{label: expandsTo, detail: strings.Join(names, ", "), detailSep: " "})
			}
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// taskCheckText is a task's check as it runs: the copy comparison first, when it has one.
func taskCheckText(task gorun.Task) string {
	if !task.CheckCopies {
		return task.Check
	}
	return strings.TrimSuffix("compare copies (md5); "+task.Check, "; ")
}

// templatesLabel says whether a task's settings are templates, or raw.
func templatesLabel(raw bool) string {
	if raw {
		return "off (raw = true): used exactly as written"
	}
	return "on: filled in for each server"
}

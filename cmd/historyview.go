package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jenmud/gorun/history"
	"github.com/jenmud/gorun/internal/hints"
	"github.com/jenmud/gorun/internal/store"
)

// historyState is which history screen is showing.
type historyState int

const (
	historyList historyState = iota
	historyDetail
)

// historyItem is a row of a run's left pane: a server, or one of its tasks.
type historyItem struct {
	isServer bool
	server   string
	taskIdx  int
}

// historySection is a foldable block of a run's right pane, such as a task's stdout.
type historySection struct {
	key    string
	title  string
	lines  []string
	output bool // what the task printed: open until it is closed
}

// historyPanelRow is one line of the right pane: a detail line, a section heading or a line inside a section.
type historyPanelRow struct {
	text        string
	section     int
	sectionHead bool
}

// historyModel is the history screen: the list of saved runs, and one run opened with its servers and tasks.
type historyModel struct {
	expanded    map[string]bool
	loadedTasks map[string]bool
	toggled     map[string]bool // the sections opened, or for output, closed
	loadingTask string          // the task being loaded, so it is asked for once
	pendingCopy bool
	listCursor  int
	status      string
	helpOpen    bool
	state       historyState
	st          *store.Store
	runs        []store.RunSummary
	cursor      int
	offset      int
	leftOffset  int
	rightOffset int
	rightCursor int
	focusRight  bool
	width       int
	height      int
	run         *store.RunDetail
	items       []historyItem
	err         error
	askKeep     bool
	keepInput   string
	askDelete   bool // a delete waits for a yes

	// query filters the runs list, or an opened run's servers and tasks; listQuery keeps the
	// list's while a run is open
	query     string
	listQuery string
	filtering bool
	chord     keyChord

	// embedded is set when the history is a tab of the server picker, where esc and q
	// on the runs list go back to the servers instead of quitting
	embedded bool
}

// newHistoryModel returns the history screen for the runs in st, starting on the list.
func newHistoryModel(st *store.Store) historyModel {
	return historyModel{
		state:       historyList,
		st:          st,
		width:       80,
		height:      24,
		expanded:    map[string]bool{},
		loadedTasks: map[string]bool{},
		toggled:     map[string]bool{},
	}
}

// Init loads the list of runs.
func (m historyModel) Init() tea.Cmd {
	return func() tea.Msg { return m.loadRuns() }
}

// historyRunsMsg carries the loaded list of runs.
type historyRunsMsg struct {
	runs []store.RunSummary
	err  error
}

// historyRunMsg carries one loaded run.
type historyRunMsg struct {
	run *store.RunDetail
	err error
}

// historyTaskMsg carries one task loaded with its command and output.
type historyTaskMsg struct {
	task store.TaskDetail
	err  error
}

// historyCopyClearMsg clears the "copied" status line.
type historyCopyClearMsg struct{}

// listRows returns how many runs fit on the runs list: each run takes three lines (summary,
// its details and a blank line), under the title (two lines) and above the key hints.
func (m historyModel) listRows() int {
	return max((m.height-3)/3, 1)
}

// loadRuns reads every saved run, newest first.
func (m historyModel) loadRuns() tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	runs, err := m.st.ListRuns(ctx)
	slices.Reverse(runs)
	return historyRunsMsg{runs: runs, err: err}
}

// loadRun reads one run with its servers and tasks.
func (m historyModel) loadRun(id string) tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	run, err := m.st.GetRun(ctx, id)
	if err != nil {
		return historyRunMsg{run: nil, err: err}
	}
	return historyRunMsg{run: run, err: nil}
}

// loadTask reads one task with its command, output, envvars and vars.
func (m historyModel) loadTask(runID, server, task string) tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	td, err := m.st.GetTask(ctx, runID, server, task)
	return historyTaskMsg{task: td, err: err}
}

// isServerExpanded reports whether a server's tasks are visible.
func (m historyModel) isServerExpanded(server string) bool { return m.expanded[server] }

// buildItemsForRun lists the run's servers, slowest first, each followed by its tasks, slowest first, and resets the cursors.
func (m *historyModel) buildItemsForRun(run *store.RunDetail) {
	items := []historyItem{}
	if run == nil {
		m.items = items
		m.cursor = 0
		m.offset = 0
		return
	}
	servers := run.Servers
	if len(servers) == 0 {
		seen := map[string]bool{}
		for _, t := range run.Tasks {
			if !seen[t.Server] {
				servers = append(servers, t.Server)
				seen[t.Server] = true
			}
		}
	}
	// sort servers slowest to fastest by total task duration
	durByServer := map[string]time.Duration{}
	for i := range run.Tasks {
		durByServer[run.Tasks[i].Server] += run.Tasks[i].Duration
	}
	sort.SliceStable(servers, func(i, j int) bool {
		return durByServer[servers[i]] > durByServer[servers[j]]
	})
	for _, srv := range servers {
		items = append(items, historyItem{isServer: true, server: srv})
		tasks := []int{}
		for i := range run.Tasks {
			if run.Tasks[i].Server == srv {
				tasks = append(tasks, i)
			}
		}
		sort.SliceStable(tasks, func(i, j int) bool {
			return run.Tasks[tasks[i]].Duration > run.Tasks[tasks[j]].Duration
		})
		for _, i := range tasks {
			items = append(items, historyItem{isServer: false, server: srv, taskIdx: i})
		}
	}
	m.items = items
	m.cursor = 0
	m.offset = 0
	m.leftOffset = 0
	m.rightOffset = 0
	m.rightCursor = 0
	m.focusRight = false
	m.expanded = map[string]bool{}
	m.loadedTasks = map[string]bool{}
	m.toggled = map[string]bool{}
	m.loadingTask = ""
}

// visibleItems returns the indexes of the rows showing: every server, and the tasks of expanded ones.
// With a query, it shows the servers whose name holds it, and every task whose name holds it
// with its server.
func (m historyModel) visibleItems() []int {
	visible := make([]int, 0, len(m.items))
	q := strings.ToLower(strings.TrimSpace(m.query))
	if q == "" || m.run == nil {
		for i, item := range m.items {
			if item.isServer || m.isServerExpanded(item.server) {
				visible = append(visible, i)
			}
		}
		return visible
	}
	named, holds, task := map[string]bool{}, map[string]bool{}, map[int]bool{}
	for i, item := range m.items {
		switch {
		case item.isServer:
			named[item.server] = strings.Contains(strings.ToLower(item.server), q)
		case item.taskIdx >= 0 && item.taskIdx < len(m.run.Tasks) &&
			strings.Contains(strings.ToLower(m.run.Tasks[item.taskIdx].Name), q):
			task[i], holds[item.server] = true, true
		}
	}
	for i, item := range m.items {
		if item.isServer && (named[item.server] || holds[item.server]) ||
			!item.isServer && (task[i] || named[item.server] && m.isServerExpanded(item.server)) {
			visible = append(visible, i)
		}
	}
	return visible
}

// moveLeftCursor moves the left pane's cursor by delta rows, scrolling to keep it in view.
func (m *historyModel) moveLeftCursor(delta int) {
	visible := m.visibleItems()
	if len(visible) == 0 {
		m.cursor = 0
		return
	}
	pos := 0
	for i, idx := range visible {
		if idx == m.cursor {
			pos = i
			break
		}
	}
	pos = max(0, min(pos+delta, len(visible)-1))
	m.cursor = visible[pos]
	m.rightOffset = 0
	m.rightCursor = 0
	if pos < m.leftOffset {
		m.leftOffset = pos
	}
	if pos >= m.leftOffset+m.detailRows() {
		m.leftOffset = pos - m.detailRows() + 1
	}
}

// detailRows is how many rows fit in each pane of an opened run.
func (m historyModel) detailRows() int {
	return max(m.height-detailTop-2, 3)
}

// currentItem returns the row under the left pane's cursor.
func (m historyModel) currentItem() (historyItem, bool) {
	if m.cursor < 0 || m.cursor >= len(m.items) {
		return historyItem{}, false
	}
	return m.items[m.cursor], true
}

// detailSections returns the right pane for the row under the cursor: its summary lines and its foldable sections.
func (m historyModel) detailSections() ([]string, []historySection) {
	item, ok := m.currentItem()
	if !ok || m.run == nil {
		return nil, nil
	}
	sections := []historySection{}
	add := func(key, title string, lines []string) {
		if len(lines) > 0 {
			sections = append(sections, historySection{key: item.server + ":" + key, title: title, lines: lines})
		}
	}
	env := func(key, title string, v map[string]string) {
		if len(v) > 0 {
			add(key, title, envTableLines(v, max(m.width*2/3-6, 8)))
		}
	}
	vars := func(key, title string, v map[string]any) {
		if len(v) > 0 {
			add(key, title, varsTableLines(v))
		}
	}

	meta := []string{}
	if item.isServer {
		address := m.run.ServerAddress[item.server]
		if address == "" {
			address = item.server
		}
		meta = append(meta, headerStyle.Render(item.server), mutedStyle.Render(address))
		if msg := m.run.ServerErrors[item.server]; msg != "" {
			meta = append(meta, "", failStyle.Render("✗ "+msg))
			meta = append(meta, m.fixLines(-1, msg)...)
		}
		meta = append(meta, "")
	} else if task := m.taskOf(item); task != nil {
		meta = append(meta, headerStyle.Render(task.Name), mutedStyle.Render(item.server),
			historyTaskState(task.State)+mutedStyle.Render(" · "+task.Duration.Round(time.Millisecond).String()))
		if task.ExitCode != 0 || task.State == store.StateFailed {
			meta = append(meta, failStyle.Render(fmt.Sprintf("Exit code: %d", task.ExitCode)))
		}
		if task.State == store.StateFailed {
			meta = append(meta, m.fixLines(task.ExitCode, task.Stderr+"\n"+task.Stdout)...)
		}
		meta = append(meta, "")

		scope := task.Name + ":"
		output := func(key, title, text string) {
			if strings.TrimSpace(text) != "" {
				add(scope+key, title, outputLines(text))
				sections[len(sections)-1].output = true
			}
		}
		// noOutput says so when a command that ran printed nothing, so it doesn't look lost
		noOutput := func(key, title, stdout, stderr string) {
			if strings.TrimSpace(stdout+stderr) == "" {
				output(key, title, noOutputText)
			}
		}
		// a check and a verify are shown like the command: its command, stdout and stderr
		step := func(key, title string, s *store.Step) {
			if s != nil {
				add(scope+key+"-command", title+" command · "+stepLabel(s), commandLines(s.Command))
				output(key+"-stdout", title+" output", s.Stdout)
				output(key+"-stderr", title+" error output", s.Stderr)
				noOutput(key+"-stdout", title+" output", s.Stdout, s.Stderr)
			}
		}
		step("check", "Check", task.Check)
		add(scope+"command", "Command", commandLines(task.Command))
		output("stderr", "Error output", task.Stderr)
		output("stdout", "Output", task.Stdout)
		// the command is empty until the task has loaded, and its output with it
		if task.Command != "" && (task.State == store.StateDone || task.State == store.StateFailed) {
			noOutput("stdout", "Output", task.Stdout, task.Stderr)
		}
		step("verify", "Verify", task.Verify)
		env(scope+"env", "Task env vars", task.EnvVars)
		vars(scope+"vars", "Task vars", task.Vars)
	}
	env("env", "Server env vars", m.run.ServerEnvVars[item.server])
	vars("vars", "Server vars", m.run.ServerVars[item.server])
	env("run-env", "Run env vars", m.run.RunEnvVars)
	vars("run-vars", "Run vars", m.run.RunVars)
	return meta, sections
}

// taskOf returns the task of a row, or nil for a server's.
func (m historyModel) taskOf(item historyItem) *store.TaskDetail {
	if m.run == nil || item.isServer || item.taskIdx < 0 || item.taskIdx >= len(m.run.Tasks) {
		return nil
	}
	return &m.run.Tasks[item.taskIdx]
}

// fixLines suggests how to fix a failure, when gorun knows the error.
func (m historyModel) fixLines(code int, output string) []string {
	fix := hints.For(code, output)
	if fix == "" {
		return nil
	}
	_, width := m.paneWidths()
	return wrapText(okStyle.Render("Likely fix: ")+fix, width-3)
}

// noOutputText stands in for the output of a command that printed nothing.
const noOutputText = "(no output)"

// commandLines splits a command into lines, the first after a $ prompt.
func commandLines(command string) []string {
	if command == "" {
		return nil
	}
	lines := outputLines(command)
	for i, line := range lines {
		prefix := "  "
		if i == 0 {
			prefix = "$ "
		}
		lines[i] = prefix + line
	}
	return lines
}

// outputLines splits a task's output into lines.
func outputLines(s string) []string {
	s = strings.NewReplacer("\r", "", "\t", "    ").Replace(s)
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}

// stepLabel is a check or verify's exit code and duration, e.g. "exit 1, 12ms".
func stepLabel(s *store.Step) string {
	return fmt.Sprintf("exit %d, %s", s.ExitCode, time.Duration(s.Duration).Round(time.Millisecond))
}

// historyTaskMarks are the mark, word and colour of each state a task can be in.
var historyTaskMarks = map[int]struct {
	mark, word string
	style      lipgloss.Style
}{
	store.StateRunning:   {"●", "running", skipStyle},
	store.StateDone:      {"✓", "done", okStyle},
	store.StateFailed:    {"✗", "failed", failStyle},
	store.StateSkipped:   {"⊘", "skipped", skipStyle},
	store.StateUnchanged: {"=", "unchanged", mutedStyle},
	store.StateWouldRun:  {"~", "would run", skipStyle},
	store.StatePending:   {"○", "pending", mutedStyle},
}

// historyTaskState renders a task's state as a coloured label.
func historyTaskState(state int) string {
	s := historyTaskMarks[state]
	return s.style.Render(s.mark + " " + s.word)
}

// runStatus is a run's outcome as a coloured label.
func runStatus(r store.RunSummary) string {
	switch {
	case !r.Finished:
		return skipStyle.Render("● running")
	case r.Success:
		return okStyle.Render("✓ success")
	}
	return failStyle.Render("✗ failed ")
}

// friendlyTime is when a run started: the time for today and yesterday, else the date too.
func friendlyTime(t, now time.Time) string {
	t = t.Local()
	switch day := t.Format(time.DateOnly); day {
	case now.Format(time.DateOnly):
		return "today " + t.Format("15:04")
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return "yesterday " + t.Format("15:04")
	}
	return t.Format("Mon 2 Jan 2006 15:04")
}

// detailPanelRows lays the right pane out as rows: the summary, then each section's heading and, when open, its lines.
func (m historyModel) detailPanelRows(meta []string, sections []historySection) []historyPanelRow {
	rows := make([]historyPanelRow, 0, len(meta)+len(sections))
	for _, line := range meta {
		rows = append(rows, historyPanelRow{text: line, section: -1})
	}
	for i, section := range sections {
		open := m.sectionOpen(section)
		rows = append(rows, historyPanelRow{text: headerStyle.Render(foldMark(open) + " " + section.title), section: i, sectionHead: true})
		if open {
			for _, line := range section.lines {
				rows = append(rows, historyPanelRow{text: "  " + line, section: i})
			}
		}
	}
	return rows
}

// sectionOpen reports whether a section shows its lines.
func (m historyModel) sectionOpen(s historySection) bool { return m.toggled[s.key] != s.output }

// panelRows is the right pane for the row under the cursor.
func (m historyModel) panelRows() []historyPanelRow { return m.detailPanelRows(m.detailSections()) }

// ensureRightCursorVisible clamps the right pane's cursor to rows and scrolls to keep it in view.
func (m *historyModel) ensureRightCursorVisible(rows []historyPanelRow) {
	if len(rows) == 0 {
		m.rightOffset = 0
		m.rightCursor = 0
		return
	}
	m.rightCursor = max(0, min(m.rightCursor, len(rows)-1))
	visible := m.detailRows()
	line := m.rightCursor
	if line < m.rightOffset {
		m.rightOffset = line
	} else if line >= m.rightOffset+visible {
		m.rightOffset = line - visible + 1
	}
}

// moveRightCursor moves the right pane's cursor by delta rows.
func (m *historyModel) moveRightCursor(delta int) {
	m.rightCursor += delta
	m.ensureRightCursorVisible(m.panelRows())
}

// focusDetails moves to the right pane, on its first section to start with, or back to the left.
func (m *historyModel) focusDetails(on bool) {
	m.focusRight = on
	if on && m.rightCursor == 0 {
		rows := m.panelRows()
		m.rightCursor = max(0, slices.IndexFunc(rows, func(r historyPanelRow) bool { return r.sectionHead }))
		m.ensureRightCursorVisible(rows)
	}
}

// toggleRightSection opens or closes the section the right pane's cursor is in.
func (m *historyModel) toggleRightSection() {
	_, sections := m.detailSections()
	rows := m.panelRows()
	if m.rightCursor >= len(rows) || rows[m.rightCursor].section < 0 {
		return
	}
	i := rows[m.rightCursor].section
	key := sections[i].key
	m.toggled[key] = !m.toggled[key]
	rows = m.panelRows()
	m.rightCursor = slices.IndexFunc(rows, func(r historyPanelRow) bool { return r.sectionHead && r.section == i })
	if m.sectionOpen(sections[i]) {
		// bring what it opened into view, as much as fits under its heading
		end := m.rightCursor + len(sections[i].lines)
		m.rightOffset = min(m.rightCursor, max(m.rightOffset, end-m.detailRows()+1))
	}
	m.ensureRightCursorVisible(rows)
}

// withTask loads the selected task's command and output, unless it has them already.
func (m historyModel) withTask() (tea.Model, tea.Cmd) {
	item, _ := m.currentItem()
	task := m.taskOf(item)
	if m.state != historyDetail || m.st == nil || task == nil {
		return m, nil
	}
	key := task.Server + "\x00" + task.Name
	if m.loadedTasks[key] || m.loadingTask == key {
		return m, nil
	}
	m.loadingTask = key
	id, server, name := m.run.ID, task.Server, task.Name
	return m, func() tea.Msg { return m.loadTask(id, server, name) }
}

// showFailure opens the first server that failed, with the cursor on what went wrong there.
func (m *historyModel) showFailure() {
	for i, item := range m.items {
		task := m.taskOf(item)
		if m.run.ServerErrors[item.server] == "" && (task == nil || task.State != store.StateFailed) {
			continue
		}
		if task != nil {
			m.expanded[item.server] = true
		}
		m.cursor = i
		m.moveLeftCursor(0)
		return
	}
}

// Update handles loaded data, key presses and the mouse, and loads the task under the cursor.
func (m historyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	return withTask(next, cmd)
}

// withTask loads the task under the cursor of the history in model, after an update to it.
func withTask(model tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	next, load := model.(historyModel).withTask()
	switch {
	case load == nil:
		return next, cmd
	case cmd == nil:
		return next, load
	}
	return next, tea.Batch(cmd, load)
}

// update is Update without loading the task.
func (m historyModel) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.helpOpen {
		if key, ok := msg.(tea.KeyPressMsg); ok {
			m.helpOpen = false
			if key.String() == "ctrl+c" {
				return m, tea.Quit
			}
		}
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case historyRunsMsg:
		if m.state == historyDetail {
			m.query = m.listQuery
			m.cursor = m.listCursor
		}
		m.runs = msg.runs
		m.err = msg.err
		m.run = nil
		m.items = nil
		m.state = historyList
		m.refilter()
		return m, nil
	case historyRunMsg:
		m.run = msg.run
		m.err = msg.err
		if m.run != nil {
			m.listCursor = m.cursor
			m.listQuery, m.query, m.filtering = m.query, "", false
			m.status = ""
			m.buildItemsForRun(m.run)
			m.state = historyDetail
			m.showFailure()
		}
		return m, nil
	case historyTaskMsg:
		m.loadingTask = ""
		m.loadedTasks[msg.task.Server+"\x00"+msg.task.Name] = true
		if msg.err != nil {
			m.status = failStyle.Render("Couldn't load the task: ") + msg.err.Error()
			return m, nil
		}
		cmdToCopy := ""
		if m.run != nil {
			for i := range m.run.Tasks {
				if m.run.Tasks[i].Server == msg.task.Server && m.run.Tasks[i].Name == msg.task.Name {
					// the whole task: command, output, envvars, vars, and its check and verify
					m.run.Tasks[i] = msg.task
					if m.pendingCopy {
						cmdToCopy = msg.task.Command
					}
					break
				}
			}
			m.pendingCopy = false
		}
		return m, m.copyCommand(cmdToCopy)
	case historyCopyClearMsg:
		m.status = ""
		return m, nil
	case tea.KeyPressMsg:
		return m.keyPress(msg)
	case tea.MouseWheelMsg:
		if msg.Button == tea.MouseWheelUp {
			return m.handleKey("up")
		}
		return m.handleKey("down")
	case tea.MouseClickMsg:
		return m.click(msg.X, msg.Y)
	}
	return m, nil
}

// copyCommand copies a command to the clipboard, and says so for a moment.
func (m *historyModel) copyCommand(command string) tea.Cmd {
	if command == "" {
		return nil
	}
	m.status = okStyle.Render("Copied the command.")
	return tea.Batch(tea.SetClipboard(command), tea.Tick(2*time.Second, func(time.Time) tea.Msg { return historyCopyClearMsg{} }))
}

// click moves to the row at screen position x, y, and opens it when the cursor is there already.
func (m historyModel) click(x, y int) (tea.Model, tea.Cmd) {
	if m.typing() {
		return m, nil
	}
	if m.state == historyList {
		i := m.offset + (y-2)/3
		if y < 2 || i >= len(m.shownRuns()) || (y-2)/3 >= m.listRows() {
			return m, nil
		}
		if i == m.cursor {
			return m.handleKey("enter")
		}
		m.cursor = i
		return m, nil
	}
	row := y - detailTop
	if row < 0 || row >= m.detailRows() {
		return m, nil
	}
	if left, _ := m.paneWidths(); x >= left {
		if row += m.rightOffset; row < len(m.panelRows()) {
			m.focusRight, m.rightCursor = true, row
			m.toggleRightSection()
		}
		return m, nil
	}
	m.focusRight = false
	visible := m.visibleItems()
	if row += m.leftOffset; row >= len(visible) {
		return m, nil
	}
	if visible[row] == m.cursor || m.items[visible[row]].isServer {
		m.cursor = visible[row]
		m.moveLeftCursor(0)
		return m.handleKey("enter")
	}
	m.cursor = visible[row]
	m.moveLeftCursor(0)
	return m, nil
}

// typing reports whether a search or a question takes every key.
func (m historyModel) typing() bool { return m.filtering || m.askKeep || m.askDelete }

// keyPress handles a key: the questions and the search take every key while open, then
// navigation keys (vim and plain), then the history's own keys.
func (m historyModel) keyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch {
	case key == "ctrl+c":
		return m, tea.Quit
	case m.askDelete:
		m.askDelete = false
		if id := m.runID(); id != "" && key == "y" {
			return m, m.change(func(ctx context.Context) error { return m.st.DeleteRun(ctx, id) })
		}
		return m, nil
	case m.askKeep:
		return m.keepKey(key)
	case m.filtering:
		m.query, m.filtering = editQuery(m.query, msg)
		m.refilter()
		return m, nil
	case key == "esc" && m.query != "":
		m.query = ""
		m.refilter()
		return m, nil
	}
	if !m.embedded { // in the picker, the picker reads the navigation keys and calls navigate
		act, consumed := m.chord.nav(key)
		if act != navNone {
			return m.navigate(act)
		}
		if consumed {
			return m, nil
		}
	}
	return m.handleKey(key)
}

// keepKey handles a key typed at the question of how many runs to keep.
func (m historyModel) keepKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "enter":
		m.askKeep = false
		n, err := strconv.Atoi(m.keepInput)
		if err != nil {
			return m, nil // no number, so nothing to do
		}
		return m, m.change(func(ctx context.Context) error { return m.st.TruncateRuns(ctx, n) })
	case "esc":
		m.askKeep = false
	case "backspace":
		m.keepInput = m.keepInput[:max(len(m.keepInput)-1, 0)]
	default:
		if len(key) == 1 && key[0] >= '0' && key[0] <= '9' {
			m.keepInput += key
		}
	}
	return m, nil
}

// change makes a change to the saved runs, then loads them again.
func (m historyModel) change(do func(context.Context) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := do(ctx); err != nil {
			return historyRunsMsg{runs: m.runs, err: err}
		}
		return m.loadRuns()
	}
}

// runID is the run that is open, or under the list's cursor.
func (m historyModel) runID() string {
	if m.state == historyDetail && m.run != nil {
		return m.run.ID
	}
	r, _ := m.runAtCursor()
	return r.ID
}

// handleKey handles a key by its name, after navigation keys have been turned into plain ones.
func (m historyModel) handleKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "ctrl+k":
		m.helpOpen = true
		return m, nil
	case "d":
		m.askDelete = m.runID() != ""
		return m, nil
	}
	if m.state == historyDetail {
		return m.detailKey(key)
	}
	return m.listKey(key)
}

// listKey handles a key on the list of runs.
func (m historyModel) listKey(key string) (tea.Model, tea.Cmd) {
	n := len(m.shownRuns())
	switch key {
	case "q", "esc":
		return m, tea.Quit
	case "enter", "space":
		if r, ok := m.runAtCursor(); ok {
			return m, func() tea.Msg { return m.loadRun(r.ID) }
		}
		return m, nil
	case "t":
		m.askKeep, m.keepInput = true, "10"
		return m, nil
	default:
		m.cursor += rowDelta(key, n, m.listRows())
	}
	m.cursor = max(0, min(m.cursor, n-1))
	m.offset = max(min(m.offset, m.cursor), m.cursor-m.listRows()+1)
	return m, nil
}

// rowDelta is how far a key moves the cursor in a list of n rows, page of them on screen.
func rowDelta(key string, n, page int) int {
	switch key {
	case "up":
		return -1
	case "down":
		return 1
	case "home":
		return -n
	case "end":
		return n
	}
	delta, _ := pageKeys(key, page)
	return delta
}

// detailKey handles a key in an opened run: in its servers and tasks, or in the details beside them.
func (m historyModel) detailKey(key string) (tea.Model, tea.Cmd) {
	item, _ := m.currentItem()
	switch key {
	case "q", "esc":
		m.backToList()
	case "tab":
		m.focusDetails(!m.focusRight)
	case "left":
		if m.focusRight {
			m.focusRight = false
		} else {
			m.expanded[item.server] = false
			for m.cursor > 0 && !m.items[m.cursor].isServer {
				m.cursor--
			}
			m.moveLeftCursor(0)
		}
	case "right", "enter", "space":
		switch {
		case m.focusRight && key != "right":
			m.toggleRightSection()
		case item.isServer && (key != "right" || !m.isServerExpanded(item.server)):
			m.expanded[item.server] = !m.isServerExpanded(item.server)
		default:
			m.focusDetails(true)
		}
	case "y", "c":
		if task := m.taskOf(item); task != nil {
			if m.st != nil && !m.loadedTasks[task.Server+"\x00"+task.Name] {
				m.pendingCopy = true
				return m, nil // copied once it has loaded
			}
			return m, m.copyCommand(task.Command)
		}
	default:
		if m.focusRight {
			m.moveRightCursor(rowDelta(key, len(m.panelRows()), m.detailRows()-1))
		} else {
			m.moveLeftCursor(rowDelta(key, len(m.items), m.detailRows()-1))
		}
	}
	return m, nil
}

// navigate handles a navigation action, from a vim key or its plain equivalent.
func (m historyModel) navigate(act navAction) (tea.Model, tea.Cmd) {
	key := keyFor(act)
	switch act {
	case navFilter:
		m.filtering = true
		return m, nil
	case navHelp:
		m.helpOpen = true
		return m, nil
	case navPaneLeft, navPaneRight, navPaneNext:
		if m.state == historyDetail {
			m.focusDetails(act == navPaneRight || act == navPaneNext && !m.focusRight)
		}
		return m, nil
	case navRight:
		if m.state == historyList {
			key = "enter" // it opens the run
		}
	}
	return withTask(m.handleKey(key))
}

// refilter keeps the cursor on a row the filter still shows.
func (m *historyModel) refilter() {
	if m.state == historyList {
		m.cursor = max(0, min(m.cursor, len(m.shownRuns())-1))
		m.offset = max(0, m.cursor-m.listRows()+1)
		return
	}
	m.leftOffset = 0
	m.moveLeftCursor(0)
}

// backToList closes the opened run and returns to the runs list where it was.
func (m *historyModel) backToList() {
	m.state = historyList
	m.run = nil
	m.items = nil
	m.status = ""
	m.query, m.filtering = m.listQuery, false
	m.cursor = m.listCursor
	if n := len(m.shownRuns()); m.cursor >= n {
		m.cursor = max(n-1, 0)
	}
}

// shownRuns is the indexes of the runs the filter keeps, in order. The list's cursor counts
// these, not every run.
func (m historyModel) shownRuns() []int {
	q := strings.ToLower(strings.TrimSpace(m.query))
	out := make([]int, 0, len(m.runs))
	for i, r := range m.runs {
		if m.state != historyList || q == "" || runMatches(r, q) {
			out = append(out, i)
		}
	}
	return out
}

// runAtCursor is the run under the list's cursor.
func (m historyModel) runAtCursor() (store.RunSummary, bool) {
	shown := m.shownRuns()
	if m.cursor < 0 || m.cursor >= len(shown) {
		return store.RunSummary{}, false
	}
	return m.runs[shown[m.cursor]], true
}

// runMatches reports whether a run's ID, title, status, start time, host or origin holds q,
// which is lower case.
func runMatches(r store.RunSummary, q string) bool {
	status := "running"
	if r.Finished {
		status = "failed"
		if r.Success {
			status = "success"
		}
	}
	fields := []string{r.ID, r.Title, status, r.StartedAt.Format("2006-01-02 15:04:05"), r.Hostname}
	if r.Origin != nil {
		fields = append(fields, r.Origin.Where(), r.Origin.Trigger)
	}
	text := strings.Join(fields, "\x00")
	return strings.Contains(strings.ToLower(text), q)
}

// historyHelp lists the history's own keys.
var historyHelp = helpSection{"Past runs", []hint{
	{"enter", "open a run, a server's tasks, or a detail"},
	{"tab", "go to the details of a server or task, and back"},
	{"y", "copy the selected task's command"},
	{"d", "delete the run: it asks first"},
	{"t", "keep only the newest runs: it asks how many"},
	{"q, esc", "go back, or quit"},
}}

// footer is the question being asked, or the search, or the keys that work here.
func (m historyModel) footer(hints ...hint) string {
	switch {
	case m.askDelete:
		return failStyle.Render("Delete this run from the history?") + "  " + hintLine(m.width-35, hint{"y", "delete"}, hint{"any other key", "keep it"})
	case m.askKeep:
		return "How many of the newest runs to keep? " + serverStyle.Render(m.keepInput) + cursorStyle.Render("▏") + "  " + hintLine(m.width-42, hint{"enter", "delete the rest"}, hint{"esc", "cancel"})
	case m.filtering:
		return hintLine(m.width, searchHints...)
	}
	return hintLine(m.width, hints...)
}

// View draws the help, the opened run, or the list of runs.
func (m historyModel) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	badge := titleStyle.Render("gorun history")
	switch {
	case m.helpOpen:
		v.SetContent(badge + "\n\n" + strings.Join(helpLines(m.embedded, historyHelp), "\n") + "\n" + mutedStyle.Render("Any key closes this."))
	case m.state == historyDetail && m.run != nil:
		v.SetContent(badge + "\n" + strings.Join(m.runLines(), "\n"))
	default:
		v.SetContent(badge + "\n" + strings.Join(m.listLines(), "\n"))
	}
	return v
}

// listLines draws the runs, newest first, under the title line.
func (m historyModel) listLines() []string {
	shown := m.shownRuns()
	line := ""
	if m.filtering || m.query != "" {
		line = " " + searchLine(m.query, m.filtering, fmt.Sprintf("%d of %s", len(shown), plural(len(m.runs), "run")))
	}
	lines := []string{line}
	switch {
	case m.err != nil:
		lines = append(lines, failStyle.Render("The history can't be read: ")+m.err.Error(), "")
	case len(m.runs) == 0:
		lines = append(lines, "  No runs yet. Every run you make is saved here.", "")
	case len(shown) == 0:
		lines = append(lines, "  No runs match. Press esc to clear the search.", "")
	default:
		start := max(min(m.offset, m.cursor), m.cursor-m.listRows()+1)
		for i := start; i < min(start+m.listRows(), len(shown)); i++ {
			lines = append(lines, m.listRow(m.runs[shown[i]], i == m.cursor)...)
		}
	}
	back := hint{"q", "quit"}
	if m.embedded {
		back = hint{"esc", "back to servers"}
	}
	return append(lines, m.footer(hint{"↑↓", "move"}, hint{"enter", "open"}, hint{"/", "search"}, hint{"d", "delete"}, back, hint{"t", "tidy up"}, helpHint))
}

// listRow draws a run: how it went, its title and when, then the details and a blank line.
func (m historyModel) listRow(r store.RunSummary, selected bool) []string {
	first := runStatus(r) + "  " + highlightQuery(r.Title, m.query, serverStyle) + mutedStyle.Render("  "+friendlyTime(r.StartedAt, time.Now()))
	if r.CheckOnly {
		first += mutedStyle.Render("  · dry run")
	}

	bits := []string{}
	add := func(style lipgloss.Style, text string) {
		if text != "" {
			bits = append(bits, highlightQuery(text, m.query, style))
		}
	}
	if r.Servers > 0 {
		add(mutedStyle, plural(r.Servers, "server"))
	}
	if r.Finished {
		add(timeStyle, formatDuration(r.Duration))
	}
	if r.Failed > 0 {
		add(failStyle, fmt.Sprintf("%d failed", r.Failed))
	}
	if where := r.Origin.Where(); where != "" {
		add(mutedStyle, where)
		add(mutedStyle, r.Origin.Trigger)
	} else {
		add(mutedStyle, r.Hostname)
	}
	add(mutedStyle, shortID(r.ID))
	second := truncateANSI("              "+strings.Join(bits, mutedStyle.Render(" · ")), m.width)

	if !selected {
		return []string{truncateANSI("  "+first, m.width), second, ""}
	}
	return []string{highlightSelectedRow(cursorStyle.Render("▶ ")+first, m.width), second, ""}
}

// detailTop is the screen row of the first row of an opened run's panes.
const detailTop = 4

// paneWidths are the widths of an opened run's panes, borders included.
func (m historyModel) paneWidths() (left, right int) {
	left = max(m.width/3, 24)
	if left > m.width-18 {
		left = max(m.width/2, 1)
	}
	return left, max(m.width-left, 1)
}

// runLines draws an opened run under the title line: servers and tasks on the left, the selected
// one's details on the right.
func (m historyModel) runLines() []string {
	run := m.run
	leftWidth, rightWidth := m.paneWidths()
	height := m.detailRows()

	summary := []string{run.StartedAt.Local().Format("2006-01-02 15:04:05"), plural(run.TotalTasks, "task")}
	if run.Failed > 0 {
		summary = append(summary, fmt.Sprintf("%d failed", run.Failed))
	}
	if run.Skipped > 0 {
		summary = append(summary, fmt.Sprintf("%d skipped", run.Skipped))
	}
	summary = append(summary, formatDuration(run.Duration))
	lines := []string{
		truncateANSI(" "+runStatus(run.RunSummary)+"  "+serverStyle.Render(run.Title)+"  "+mutedStyle.Render(strings.Join(summary, " · ")), m.width),
		truncateANSI(" "+mutedStyle.Render(strings.Join(append(run.Origin.Bits(), shortID(run.ID)), " · ")), m.width),
	}
	if m.filtering || m.query != "" {
		lines[1] = truncateANSI(" "+searchLine(m.query, m.filtering, plural(len(m.visibleItems()), "row")), m.width)
	}
	if m.status != "" {
		lines[1] = truncateANSI(" "+m.status, m.width)
	}

	title := "What happened"
	rows := m.panelRows()
	offset := max(0, min(m.rightOffset, len(rows)-height))
	if len(rows) > height {
		title += fmt.Sprintf(" · %d-%d of %d", offset+1, min(offset+height, len(rows)), len(rows))
	}
	details := []string{}
	for i := offset; i < min(offset+height, len(rows)); i++ {
		line := truncateANSI(" "+rows[i].text, rightWidth-2)
		if m.focusRight && i == m.rightCursor {
			line = highlightSelectedRow(line, rightWidth-2)
		}
		details = append(details, line)
	}

	left := paneBox("Servers and tasks", m.itemLines(leftWidth-2, height), leftWidth, height, !m.focusRight)
	right := paneBox(title, details, rightWidth, height, m.focusRight)
	for i := range left {
		lines = append(lines, left[i]+right[i])
	}
	hints := []hint{{"↑↓", "move"}, {"enter", "open"}, {"tab", "details"}, {"y", "copy command"}, {"d", "delete"}, {"/", "search"}, {"esc", "back to runs"}, helpHint}
	if m.focusRight {
		hints = []hint{{"↑↓", "move"}, {"enter", "open/close"}, {"tab", "back to tasks"}, {"y", "copy command"}, {"esc", "back to runs"}, helpHint}
	}
	return append(lines, m.footer(hints...))
}

// itemLines draws the rows of an opened run's left pane that are on screen.
func (m historyModel) itemLines(width, height int) []string {
	visible := m.visibleItems()
	if len(visible) == 0 {
		return []string{mutedStyle.Render("  Nothing to show.")}
	}
	lines := []string{}
	offset := max(0, min(m.leftOffset, len(visible)-height))
	for _, i := range visible[offset:min(offset+height, len(visible))] {
		item := m.items[i]
		var line string
		if task := m.taskOf(item); task != nil {
			s, duration := historyTaskMarks[task.State], ""
			if task.Duration > 0 {
				duration = "  " + formatDuration(task.Duration)
			}
			line = "  " + s.style.Render(s.mark) + " " + highlightQuery(task.Name, m.query, lipgloss.NewStyle()) + timeStyle.Render(duration)
		} else {
			line = foldMark(m.isServerExpanded(item.server)) + " " + highlightQuery(item.server, m.query, serverStyle)
			if m.serverFailed(item.server) {
				line += failStyle.Render("  ✗")
			}
		}
		if i != m.cursor {
			lines = append(lines, truncateANSI("  "+line, width))
			continue
		}
		line = truncateANSI(cursorStyle.Render("▶ ")+line, width)
		if !m.focusRight {
			line = highlightSelectedRow(line, width)
		}
		lines = append(lines, line)
	}
	return lines
}

// serverFailed reports whether a server, or one of its tasks, failed in the opened run.
func (m historyModel) serverFailed(server string) bool {
	return m.run.ServerErrors[server] != "" || slices.ContainsFunc(m.run.Tasks, func(t store.TaskDetail) bool {
		return t.Server == server && t.State == store.StateFailed
	})
}

// shortID returns the start of a run ID, enough to tell runs apart in a list.
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// getHistoryDBPath is the history database the CLI uses: GORUN_DB_PATH, else ~/.gorun/gorun.db,
// the same as the web UI, so a gorun.db in the working folder never splits history. Its folder is
// created if needed.
func getHistoryDBPath() string {
	path := history.DefaultPath()
	if !store.IsURL(path) {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	return path
}

// runHistoryTUI runs the history screen for gorun history.
func runHistoryTUI() error {
	st, err := store.Open(getHistoryDBPath())
	if err != nil {
		return err
	}
	defer st.Close()
	p := tea.NewProgram(newHistoryModel(st), tea.WithEnvironment(append(os.Environ(), "SSH_TTY=1")))
	_, err = p.Run()
	return err
}

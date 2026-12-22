package main

import (
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jenmud/gorun"
)

// letterKeys are the plain letters that do what an alt+letter does, which many terminals and
// keyboards can't type.
var letterKeys = map[string]string{
	"a": "alt+s", "n": "alt+d", "A": "alt+a", "v": "alt+v", "r": "enter", "ctrl+r": "enter",
	"e": "alt+e", "E": "alt+E", "c": "alt+c", "C": "alt+C",
	"alt+shift+e": "alt+E", "alt+shift+c": "alt+C", "alt+A": "alt+a", "alt+shift+a": "alt+a",
}

// Update handles key presses, mouse clicks, typing in the search and window resizes.
func (m serverSelectionModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resizeTabs()
		m.buildRows() // the env vars tables fit the pane width
		return m, nil
	case historyRunsMsg, historyRunMsg, historyTaskMsg, historyCopyClearMsg:
		return m.passToHistory(msg)
	case editorFinishedMsg:
		m.editorErr = msg.err
		m.quitting = true
		return m, tea.Quit
	case tea.KeyPressMsg:
		m.notice = ""
		switch {
		case msg.String() == "ctrl+c":
			m.quitting = true
			return m, tea.Quit
		case m.helpOpen:
			return m.helpKey(msg), nil
		case m.reviewing:
			return m.reviewKey(msg.String())
		}
		return m.keyPress(msg)
	case tea.PasteMsg:
		if m.tab == tabServers && m.filtering {
			m.query += strings.Map(func(r rune) rune {
				if unicode.IsPrint(r) {
					return r
				}
				return -1
			}, msg.Content)
			m.filter()
		}
		return m, nil
	}

	if m.helpOpen {
		return m, nil
	}
	if click, ok := msg.(tea.MouseClickMsg); ok {
		if click.Button != tea.MouseLeft {
			return m, nil
		}
		if m.reviewing {
			return m.reviewClick(click.X, click.Y)
		}
		if tab, ok := m.tabAt(click.X, click.Y); ok {
			return m.showTab(tab)
		}
	}
	switch {
	case m.reviewing:
		return m, nil
	case m.tab == tabHistory:
		return m.passToHistory(msg)
	case m.tab == tabTasks:
		return m.tasksMouse(msg)
	}
	return m.serversMouse(msg)
}

// typing reports whether the tab shown takes every key as text: a search or a question.
func (m serverSelectionModel) typing() bool {
	switch m.tab {
	case tabTasks:
		return m.tasks.filtering
	case tabHistory:
		return m.historyErr == nil && m.history.typing()
	}
	return m.filtering
}

// searched reports whether the tab shown keeps a search, which esc clears first.
func (m serverSelectionModel) searched() bool {
	switch m.tab {
	case tabTasks:
		return m.tasks.query != ""
	case tabHistory:
		return m.history.query != ""
	}
	return m.query != ""
}

// keyPress handles a key: the keys that work on every tab, then the tab's own.
func (m serverSelectionModel) keyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.typing() || key == "esc" && m.searched() {
		switch m.tab {
		case tabTasks:
			return m.passToTree(msg), nil
		case tabHistory:
			return m.passToHistory(msg)
		}
		m.query, m.filtering = editQuery(m.query, msg)
		m.filter()
		return m, nil
	}

	act, consumed := m.chord.nav(key)
	switch act {
	case navNone:
		if consumed {
			return m, nil // the first key of a two-key motion
		}
	case navHelp:
		m.helpOpen = true
		return m, nil
	case navTabNext, navTabPrev, navTab1, navTab2, navTab3:
		return m.tabAction(act)
	}
	switch key {
	case "ctrl+s":
		return m.showTab(tabServers)
	case "ctrl+t", "ctrl+b": // the bundles are on the Tasks tab
		return m.showTab(tabTasks)
	case "ctrl+h":
		return m.showTab(tabHistory)
	case "ctrl+k":
		m.helpOpen = true
		return m, nil
	case "shift+tab":
		return m.tabAction(navTabNext)
	}

	if alt, ok := letterKeys[key]; ok && m.tab != tabHistory {
		key = alt
	}
	switch m.tab {
	case tabTasks:
		return m.tasksKey(msg, key, act)
	case tabHistory:
		return m.historyKey(msg, act)
	}
	return m.serversKey(key, act)
}

// tabAction shows the tab an action asks for: the next or previous, or the nth. A tab that
// isn't there is ignored.
func (m serverSelectionModel) tabAction(act navAction) (tea.Model, tea.Cmd) {
	tabs := m.tabs()
	i := slices.Index(tabs, m.tab)
	switch act {
	case navTabNext:
		return m.showTab(tabs[(i+1)%len(tabs)])
	case navTabPrev:
		return m.showTab(tabs[(i+len(tabs)-1)%len(tabs)])
	}
	if n := int(act - navTab1); n < len(tabs) {
		return m.showTab(tabs[n])
	}
	return m, nil
}

// showTab shows tab, if the picker has it. The history is reloaded each time it is shown, so it
// includes runs that finished since.
func (m serverSelectionModel) showTab(tab int) (tea.Model, tea.Cmd) {
	if tab == m.tab || !slices.Contains(m.tabs(), tab) {
		return m, nil
	}
	m.tab = tab
	if tab != tabHistory || m.historyErr != nil {
		return m, nil
	}
	return m, m.history.Init()
}

// historyKey handles a key on the History tab, where esc and q on the runs go back to the servers.
func (m serverSelectionModel) historyKey(msg tea.KeyPressMsg, act navAction) (tea.Model, tea.Cmd) {
	if key := msg.String(); (key == "esc" || key == "q") && (m.historyErr != nil || m.history.state == historyList) {
		return m.showTab(tabServers)
	}
	if act == navNone || m.historyErr != nil {
		return m.passToHistory(msg)
	}
	next, cmd := m.history.navigate(act)
	m.history = next.(historyModel)
	return m, cmd
}

// passToHistory gives msg to the history.
func (m serverSelectionModel) passToHistory(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.historyErr != nil {
		return m, nil
	}
	next, cmd := m.history.Update(msg)
	m.history = next.(historyModel)
	return m, cmd
}

// passToTree gives msg to the Tasks tab's tree.
func (m serverSelectionModel) passToTree(msg tea.Msg) serverSelectionModel {
	// the tree is shared by pointer, so copy it before updating to keep models immutable
	next, _ := m.tasks.Update(msg)
	t := next.(treeModel)
	m.tasks = &t
	return m
}

// tasksKey handles a key on the Tasks tab: checking bundles and editing a task's file, then the
// tree's own keys.
func (m serverSelectionModel) tasksKey(msg tea.KeyPressMsg, key string, act navAction) (tea.Model, tea.Cmd) {
	switch act {
	case navNone:
	case navPaneLeft, navPaneRight, navPaneNext:
		if act == navPaneNext || (act == navPaneRight) != m.tasks.detailFocus {
			return m.passToTree(keyMsg("tab")), nil
		}
		return m, nil
	default:
		return m.passToTree(keyMsg(keyFor(act))), nil
	}

	switch key {
	case "ctrl+e":
		if cmd, ok := m.tasks.editCurrentCommandFile(); ok {
			m.editorOpened = true
			return m, cmd
		}
		return m, nil
	case "alt+s", "alt+d":
		m.checkAllBundles(key == "alt+s")
		return m, nil
	case "space":
		if name, ok := m.currentBundle(); ok && !m.tasks.detailFocus {
			m.selectedBundles[name] = !m.selectedBundles[name]
			m.applyBundles()
			return m, nil
		}
	case "esc", "q":
		return m.showTab(tabServers)
	}
	return m.passToTree(msg), nil
}

// currentBundle is the bundle under the Tasks tab's cursor, if it can be checked.
func (m serverSelectionModel) currentBundle() (string, bool) {
	n := m.tasks.current()
	if n == nil || m.tasks.rows[m.tasks.cursor].depth > 0 {
		return "", false
	}
	return strings.CutPrefix(n.label, gorun.BundlePrefix)
}

// tasksMouse handles a click on the Tasks tab: on a row it moves there, on a bundle's box it
// checks it, on the row under the cursor it opens or closes it, and on a detail's heading the same.
func (m serverSelectionModel) tasksMouse(msg tea.Msg) (tea.Model, tea.Cmd) {
	click, ok := msg.(tea.MouseClickMsg)
	if !ok {
		return m.passToTree(msg), nil
	}
	t := *m.tasks
	y := click.Y - treeListTop
	if y < 0 || y >= t.pageSize() {
		return m, nil
	}
	if click.X >= t.width/2 {
		if n := t.current(); n != nil && n.task != nil {
			if i := slices.Index(n.task.sectionRows[:], y+t.detailOffset); i >= 0 {
				t.detailFocus, t.detailCursor = true, i
				m.tasks = &t
				return m.passToTree(keyMsg("enter")), nil
			}
		}
		return m, nil
	}
	row := t.offset + y
	if row >= len(t.rows) {
		return m, nil
	}
	moved := row != t.cursor || t.detailFocus
	t.cursor, t.detailFocus, t.detailOffset, t.detailCursor = row, false, 0, 0
	m.tasks = &t
	if _, bundle := m.currentBundle(); bundle && click.X >= 3 && click.X < 6 {
		return m.tasksKey(keyMsg("space"), "space", navNone)
	}
	if !moved {
		return m.passToTree(keyMsg("enter")), nil
	}
	return m, nil
}

// serversKey handles a key on the Servers tab.
func (m serverSelectionModel) serversKey(key string, act navAction) (tea.Model, tea.Cmd) {
	switch act {
	case navNone:
	case navFilter:
		m.filtering = true
		return m, nil
	case navPaneLeft:
		m.focus = paneServers
		return m, nil
	case navPaneRight:
		m.focusTasks()
		return m, nil
	case navPaneNext:
		key = "tab"
	case navTop, navBottom, navPageUp, navPageDown, navHalfUp, navHalfDown:
		m.scroll(act)
		return m, nil
	default:
		key = keyFor(act)
	}
	if m.focus == paneTasks {
		if next, ok := m.updateTasksPane(key); ok {
			return next, nil
		}
	}

	row, ok := m.currentRow()
	open, folds := m.isOpen(row)
	switch key {
	case "esc", "q":
		m.quitting = true
		return m, tea.Quit
	case "enter":
		if ok && folds && row.kind != rowServer {
			m.setOpen(row, !open)
			return m, nil
		}
		return m.review(), nil
	case "alt+a":
		m.selectAllServers()
		return m.review(), nil
	case "tab":
		m.focusTasks()
	case "alt+v":
		m.allTasks = !m.allTasks
		m.followServer()
	case "up":
		m.moveCursor(-1)
	case "down":
		m.moveCursor(1)
	case "space":
		if ok {
			m.toggleRow(row)
		}
	case "right":
		// open what is under the cursor; on an open server, go to its tasks
		if folds && !open {
			m.setOpen(row, true)
		} else if row.kind == rowServer {
			m.focusTasks()
		}
	case "left":
		// close what is under the cursor, or the server it belongs to
		if folds && open {
			m.setOpen(row, false)
		} else if s, ok := m.serverOfRow(row); ok {
			m.expandServers(false, s)
		}
	case "alt+e", "alt+c":
		if s, ok := m.current(); ok {
			m.expandServers(key == "alt+e", s)
		}
	case "alt+E", "alt+C":
		m.expandServers(key == "alt+E", m.servers...)
	case "alt+s", "alt+d":
		m.pickAll(key == "alt+s")
	}
	return m, nil
}

// focusTasks moves to the tasks pane, if it shows any tasks.
func (m *serverSelectionModel) focusTasks() {
	if len(m.taskRows()) > 0 {
		m.focus = paneTasks
	}
}

// expandServers shows or hides the details of servers.
func (m *serverSelectionModel) expandServers(open bool, servers ...gorun.Server) {
	for _, s := range servers {
		m.expanded[s.Name] = open
	}
	m.buildRows()
}

// pickAll picks every server shown, or none of them when they are all picked already; with all
// false it clears every choice. In the tasks pane it does the same to the server's tasks.
func (m *serverSelectionModel) pickAll(all bool) {
	if m.focus == paneTasks {
		if s, ok := m.focusServer(); ok {
			m.setAllTasks(s, all && m.countTasks(s) < len(s.Tasks))
		}
		return
	}
	if !all {
		clear(m.selected)
		clear(m.skipped)
		return
	}
	every := true
	for _, match := range m.matches {
		every = every && m.selected[m.servers[match.index].Name]
	}
	for _, match := range m.matches {
		if s := m.servers[match.index]; m.selected[s.Name] == every {
			m.toggleServer(s)
		}
	}
}

// serversMouse handles the mouse on the Servers tab.
func (m serverSelectionModel) serversMouse(msg tea.Msg) (tea.Model, tea.Cmd) {
	l := m.layout()
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		delta := 1
		if msg.Button == tea.MouseWheelUp {
			delta = -1
		} else if msg.Button != tea.MouseWheelDown {
			return m, nil
		}
		if msg.X >= l.leftWidth {
			m.moveTaskCursor(delta)
		} else {
			m.moveCursor(delta)
		}

	case tea.MouseClickMsg:
		m.notice = ""
		if msg.Y == l.buttonY {
			runW := lipgloss.Width(m.runButton())
			if msg.X < runW {
				return m.review(), nil
			}
			if msg.X >= runW+2 && msg.X < runW+2+lipgloss.Width(m.runAllButton()) {
				m.selectAllServers()
				return m.review(), nil
			}
		}
		if msg.Y < l.listTop || msg.Y >= l.listTop+l.rows {
			return m, nil
		}

		// clicking a task focuses the tasks pane and toggles it
		if msg.X >= l.leftWidth {
			m.focus = paneTasks
			rows := m.taskRows()
			if j := m.taskOffset(l.rows) + msg.Y - l.listTop; j < len(rows) {
				m.taskCursor = j
				m.toggleTaskRow(rows[j])
			}
			return m, nil
		}

		// clicking a server moves the cursor to it and toggles it; clicking its ▸ shows
		// or hides its details
		m.focus = paneServers
		i := l.offset + msg.Y - l.listTop
		if i >= len(m.rows) || !selectable(m.rows[i]) {
			return m, nil
		}
		row := m.rows[i]
		m.cursor = i
		m.followServer()
		if open, _ := m.isOpen(row); row.kind == rowServer && msg.X == toggleColumn {
			m.setOpen(row, !open)
			return m, nil
		}
		m.toggleRow(row)
	}
	return m, nil
}

package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/store"
)

// serverMatch is a server that matches the current filter.
type serverMatch struct {
	index     int   // into serverSelectionModel.servers
	score     int   // fuzzy match score, higher is better
	field     int   // what matched: matchName, matchHost or matchTag
	tag       int   // index into the server's tags, when field is matchTag
	positions []int // rune indexes of the matched characters, for highlighting
}

// the server fields the filter matches, best first
const (
	matchName = iota
	matchHost
	matchTag
)

// the kinds of row in the list
const (
	rowServer = iota
	rowDetail // a line of an expanded server's details
	rowHeader // a section title
	rowGroup
	rowTag
	rowEnv     // the env vars toggle of an expanded server
	rowEnvVar  // a line of an expanded server's env vars table
	rowVars    // the vars toggle of an expanded server
	rowVarLine // a line of an expanded server's vars table
)

// itemMatch is a group or tag that matches the current filter.
type itemMatch struct {
	name      string
	score     int
	positions []int
}

// selectionRow is one line of the list.
type selectionRow struct {
	kind  int
	match int       // rowServer, rowDetail, rowEnv, rowEnvVar: index into serverSelectionModel.matches
	item  itemMatch // rowGroup, rowTag: the item; rowHeader: the title
	label string    // rowDetail: the field name
	value string    // rowDetail: the field value; rowEnvVar: the rendered table line
}

// serverSelectionModel is the bubbletea model for picking which servers to deploy to.
// Typing filters the list with a fuzzy match on the server name (or hostname, or tags).
// The servers are on the left, where expanding one shows its details; the tasks of the
// server under the cursor (or of every server) are on the right, where they can be left
// out. Groups and tags select all their servers at once.
type serverSelectionModel struct {
	title      string
	servers    []gorun.Server // with Tasks resolved, so they can be listed
	groupNames []string
	tags       []string

	selected   map[string]bool
	expanded   map[string]bool // server name -> details shown
	envOpen    map[string]bool // server name -> env vars table shown
	varsOpen   map[string]bool // server name -> vars table shown
	groupsOpen bool
	tagsOpen   bool
	helpOpen   bool
	skipped    map[string]map[string]bool // server name -> task names left out of the run

	query        string
	filtering    bool     // the filter is being typed, after /
	chord        keyChord // the first key of gg, gt, gT or ctrl+w, until the second arrives
	helpOffset   int      // the first help line shown, when the help is taller than the screen
	matches      []serverMatch
	groupMatches []itemMatch
	tagMatches   []itemMatch
	rows         []selectionRow
	cursor       int // index into rows
	focus        int // paneServers or paneTasks
	allTasks     bool
	taskCursor   int // index into taskRows()
	width        int
	height       int

	// the History tab, shown when history is set up with withHistory
	tab        int
	hasHistory bool
	history    historyModel
	historyErr error // why the history database couldn't be opened

	// the Tasks tab, shown when set up with withLists: the bundles, which can be checked,
	// then the tasks
	tasks *treeModel

	// the checked bundles, and what they replace the servers' own pipelines with while any
	// are checked
	cfg             *gorun.Config
	baseServers     []gorun.Server
	selectedBundles map[string]bool

	reviewing bool   // the Ready to run? screen is shown
	dryRun    bool   // only check what would change
	notice    string // why the last key did nothing, until the next one

	confirmed    bool
	quitting     bool
	editorOpened bool
	editorErr    error
}

// the picker's tabs
const (
	tabServers = iota
	tabTasks
	tabHistory
)

var tabNames = map[int]string{tabServers: "Servers", tabTasks: "Tasks", tabHistory: "History"}

var errTaskCommandEditorClosed = errors.New("task command editor closed")

// withLists adds the Tasks tab: cfg's bundles, which space checks to run instead of the
// servers' own tasks, then its tasks, like gorun list bundles and gorun list tasks show them.
func (m serverSelectionModel) withLists(cfg *gorun.Config) serverSelectionModel {
	m.cfg = cfg
	m.baseServers = slices.Clone(m.servers)
	if m.selectedBundles == nil {
		m.selectedBundles = map[string]bool{}
	}
	bundles, tasks := pickerTaskNodes(cfg)
	nodes := append(bundles, tasks...)
	if len(nodes) == 0 {
		return m
	}
	t := newTreeModel(m.title, "tasks", nodes)
	t.embedded = true
	if len(bundles) > 0 {
		t.checkbox = func(n *treeNode) (bool, bool) {
			name, ok := strings.CutPrefix(n.label, gorun.BundlePrefix)
			if !ok {
				return false, false
			}
			return m.selectedBundles[name], true
		}
	}
	m.tasks = &t
	m.resizeTabs()
	return m
}

// tabs lists the picker's tabs in the order they are shown.
func (m serverSelectionModel) tabs() []int {
	tabs := []int{tabServers}
	if m.tasks != nil {
		tabs = append(tabs, tabTasks)
	}
	if m.hasHistory {
		tabs = append(tabs, tabHistory)
	}
	return tabs
}

// resizeTabs gives the embedded views the picker's size.
func (m *serverSelectionModel) resizeTabs() {
	m.history.width, m.history.height = m.width, m.height
	if m.tasks != nil {
		next, _ := m.tasks.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
		*m.tasks = next.(treeModel)
	}
}

// withHistory adds a History tab showing the runs in st, or err when the history
// database couldn't be opened.
func (m serverSelectionModel) withHistory(st *store.Store, err error) serverSelectionModel {
	m.hasHistory = true
	m.historyErr = err
	m.history = newHistoryModel(st)
	m.history.embedded = true
	m.history.width, m.history.height = m.width, m.height
	return m
}

// applyBundles replaces each server's pipeline with the checked bundles' tasks, or restores
// the server's own pipeline when none are checked.
func (m *serverSelectionModel) applyBundles() {
	refs := []string{}
	for _, name := range slices.Sorted(maps.Keys(m.selectedBundles)) {
		if m.selectedBundles[name] {
			refs = append(refs, gorun.BundlePrefix+name)
		}
	}
	if m.cfg == nil || len(refs) == 0 {
		m.servers = slices.Clone(m.baseServers)
		m.skipped = map[string]map[string]bool{}
		m.filter()
		m.followServer()
		return
	}

	tasks, err := m.cfg.ExpandTaskRefs(refs...)
	if err != nil {
		return
	}

	// the checked bundles replace any task filter the run started with
	m.cfg.SelectedTasks = nil

	servers := make([]gorun.Server, 0, len(m.baseServers))
	for _, base := range m.baseServers {
		server := base
		server.TaskNames = slices.Clone(tasks)
		if pipeline, err := m.cfg.ServerPipeline(server); err == nil {
			server = pipeline
		}
		if len(server.Tasks) == 0 {
			continue
		}
		servers = append(servers, server)
	}
	m.servers = servers
	m.skipped = map[string]map[string]bool{}
	m.filter()
	m.followServer()
}

// bundleSummary names the checked bundles for the server count line.
func (m serverSelectionModel) bundleSummary() string {
	names := []string{}
	for _, name := range slices.Sorted(maps.Keys(m.selectedBundles)) {
		if m.selectedBundles[name] {
			names = append(names, gorun.BundlePrefix+name)
		}
	}
	return strings.Join(names, ", ")
}

// treeContent renders the Tasks tab, under the picker's title line.
func (m serverSelectionModel) treeContent() string {
	lines := strings.Split(m.tasks.View().Content, "\n")
	lines[0] = m.titleLine()
	return strings.Join(lines, "\n")
}

// tabLabel draws a tab: the number that goes to it and its name, filled in when it is shown.
func (m serverSelectionModel) tabLabel(tab, n int) string {
	if m.tab == tab {
		return selectedRowStyle.Padding(0, 1).Render(fmt.Sprintf("%d %s", n, tabNames[tab]))
	}
	return " " + cursorStyle.Render(strconv.Itoa(n)) + " " + mutedStyle.Render(tabNames[tab]) + " "
}

// titlePrefix is the gorun badge every screen starts with.
func (m serverSelectionModel) titlePrefix() string {
	return titleStyle.Render("gorun") + " "
}

// titleLine draws the top line: the tabs, if there is more than one, then the title, on the right.
func (m serverSelectionModel) titleLine() string {
	line := m.titlePrefix()
	if len(m.tabs()) < 2 {
		return line + mutedStyle.Render(truncate(m.title, max(m.width-lipgloss.Width(line), 0)))
	}
	for i, tab := range m.tabs() {
		line += m.tabLabel(tab, i+1)
	}
	room := m.width - lipgloss.Width(line) - 2
	if room < 4 {
		return line
	}
	title := truncate(m.title, room)
	return line + strings.Repeat(" ", room+2-lipgloss.Width(title)) + mutedStyle.Render(title)
}

// tabAt returns the tab whose label is at screen position x, y.
func (m serverSelectionModel) tabAt(x, y int) (int, bool) {
	if len(m.tabs()) < 2 || y != 0 {
		return 0, false
	}
	start := lipgloss.Width(m.titlePrefix())
	for i, tab := range m.tabs() {
		w := lipgloss.Width(m.tabLabel(tab, i+1))
		if x >= start && x < start+w {
			return tab, true
		}
		start += w
	}
	return 0, false
}

// historyContent renders the History tab, under the picker's title line.
func (m serverSelectionModel) historyContent() string {
	if m.historyErr != nil {
		return m.titleLine() + "\n\n" + failStyle.Render("The history can't be opened: ") + m.historyErr.Error()
	}
	// the history view starts with its own title line; show the tabs there instead
	lines := strings.Split(m.history.View().Content, "\n")
	lines[0] = m.titleLine()
	return strings.Join(lines, "\n")
}

// newServerSelectionModel builds the picker for servers, which should have their Tasks
// resolved so they can be listed.
func newServerSelectionModel(title string, servers []gorun.Server) serverSelectionModel {
	m := serverSelectionModel{
		title:    title,
		servers:  servers,
		selected: map[string]bool{},
		expanded: map[string]bool{},
		envOpen:  map[string]bool{},
		varsOpen: map[string]bool{},
		skipped:  map[string]map[string]bool{},
		width:    80,
		height:   24,
	}
	for _, s := range servers {
		m.envOpen[s.Name] = true
		m.varsOpen[s.Name] = false
	}

	groups, tags := map[string]bool{}, map[string]bool{}
	for _, s := range servers {
		for _, g := range s.Groups {
			groups[g] = true
		}
		for _, t := range s.Tags {
			tags[t] = true
		}
	}
	m.groupNames = slices.Sorted(maps.Keys(groups))
	m.tags = slices.Sorted(maps.Keys(tags))

	m.filter()
	return m
}

// rowKey identifies a row across rebuilds: its kind and the server, task or item name.
type rowKey struct {
	kind         int
	server, name string
}

// keyOf identifies a row, so the cursor can follow it when the rows change.
func (m serverSelectionModel) keyOf(row selectionRow) rowKey {
	key := rowKey{kind: row.kind, name: row.item.name}
	if s, ok := m.serverOfRow(row); ok {
		key.server = s.Name
		key.name = row.label
	}
	return key
}

// buildRows lays out the matching groups and tags, each under a title, then the
// matching servers with the details of expanded servers under them. The cursor stays on
// the same row (or a gone detail's server) when the rows around it change.
func (m *serverSelectionModel) buildRows() {
	m.rebuildRows(m.cursorKey())
}

// cursorKey returns the key of the row under the cursor, or nil if there is none.
func (m serverSelectionModel) cursorKey() *rowKey {
	row, ok := m.currentRow()
	if !ok {
		return nil
	}
	key := m.keyOf(row)
	return &key
}

// rebuildRows is buildRows, keeping the cursor on the row identified by keep.
func (m *serverSelectionModel) rebuildRows(keep *rowKey) {
	m.rows = m.rows[:0]

	section := func(title string, kind int, items []itemMatch, open bool) {
		if len(items) == 0 {
			return
		}
		m.rows = append(m.rows, selectionRow{kind: rowHeader, item: itemMatch{name: title}})
		if !open {
			return
		}
		for _, item := range items {
			m.rows = append(m.rows, selectionRow{kind: kind, item: item})
		}
	}
	section("Groups", rowGroup, m.groupMatches, m.groupsOpen || m.query != "")
	section("Tags", rowTag, m.tagMatches, m.tagsOpen || m.query != "")
	if len(m.rows) > 0 && len(m.matches) > 0 {
		m.rows = append(m.rows, selectionRow{kind: rowHeader, item: itemMatch{name: "Servers"}})
	}

	for i, match := range m.matches {
		m.rows = append(m.rows, selectionRow{kind: rowServer, match: i})
		s := m.servers[match.index]
		if m.expanded[s.Name] {
			m.rows = append(m.rows, m.detailRows(s, i)...)
		}
	}

	if keep != nil {
		m.cursor = m.findRow(*keep)
	}
	m.cursor = max(min(m.cursor, len(m.rows)-1), 0)
	m.moveCursor(0)
}

// findRow returns the index of the row with key, falling back to its server's row for a
// detail that is no longer listed, or the current cursor if neither is found.
func (m serverSelectionModel) findRow(key rowKey) int {
	serverRow := -1
	for i, row := range m.rows {
		k := m.keyOf(row)
		if k == key {
			return i
		}
		if key.server != "" && k.kind == rowServer && k.server == key.server {
			serverRow = i
		}
	}
	if serverRow >= 0 {
		return serverRow
	}
	return m.cursor
}

// moveCursor moves the cursor by delta rows, stepping over section titles and details.
// The tasks pane follows the server the cursor lands on.
func (m *serverSelectionModel) moveCursor(delta int) {
	defer m.followServer()
	if len(m.rows) == 0 {
		m.cursor = 0
		return
	}

	step := 1
	if delta < 0 {
		step = -1
	}
	from := m.cursor
	m.cursor = max(min(m.cursor+delta, len(m.rows)-1), 0)
	for !selectable(m.rows[m.cursor]) {
		next := m.cursor + step
		if next < 0 || next >= len(m.rows) {
			// nothing selectable that way: stay put, or for a fresh list look the other way
			if delta != 0 {
				m.cursor = from
				return
			}
			step = -step
			next = m.cursor + step
			if next < 0 || next >= len(m.rows) {
				return
			}
		}
		m.cursor = next
	}
}

// currentRow returns the row under the cursor.
func (m serverSelectionModel) currentRow() (selectionRow, bool) {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return selectionRow{}, false
	}
	return m.rows[m.cursor], true
}

// selectable reports whether the cursor can stop on row.
func selectable(row selectionRow) bool {
	switch row.kind {
	case rowHeader:
		return row.item.name != "Servers"
	case rowDetail:
		return false
	}
	return true
}

// serverOfRow returns the server of a server row or of one of its detail rows.
func (m serverSelectionModel) serverOfRow(row selectionRow) (gorun.Server, bool) {
	if row.kind != rowServer && row.kind != rowDetail && row.kind != rowEnv && row.kind != rowEnvVar && row.kind != rowVars && row.kind != rowVarLine {
		return gorun.Server{}, false
	}
	return m.servers[m.matches[row.match].index], true
}

// members returns the servers in a group or with a tag.
func (m serverSelectionModel) members(row selectionRow) []gorun.Server {
	servers := []gorun.Server{}
	for _, s := range m.servers {
		if (row.kind == rowGroup && slices.Contains(s.Groups, row.item.name)) ||
			(row.kind == rowTag && slices.Contains(s.Tags, row.item.name)) {
			servers = append(servers, s)
		}
	}
	return servers
}

// countMembersSelected returns how many of a group's or tag's servers are selected, and
// how many servers it has.
func (m serverSelectionModel) countMembersSelected(row selectionRow) (int, int) {
	members := m.members(row)
	n := 0
	for _, s := range members {
		if m.selected[s.Name] {
			n++
		}
	}
	return n, len(members)
}

// taskSelected reports whether a server's task is part of the run.
func (m serverSelectionModel) taskSelected(server, task string) bool {
	return !m.skipped[server][task]
}

// countTasks returns how many of a server's tasks are selected.
func (m serverSelectionModel) countTasks(s gorun.Server) int {
	n := 0
	for _, t := range s.Tasks {
		if m.taskSelected(s.Name, t.Name) {
			n++
		}
	}
	return n
}

// toggleServer selects or deselects a server. Selecting a server whose tasks were all
// left out brings them all back.
func (m *serverSelectionModel) toggleServer(s gorun.Server) {
	m.selected[s.Name] = !m.selected[s.Name]
	if m.selected[s.Name] && len(s.Tasks) > 0 && m.countTasks(s) == 0 {
		delete(m.skipped, s.Name)
	}
}

// toggleMembers selects every server in a group or with a tag, or deselects them all if
// they are all selected already.
func (m *serverSelectionModel) toggleMembers(row selectionRow) {
	n, total := m.countMembersSelected(row)
	all := n == total
	for _, s := range m.members(row) {
		if m.selected[s.Name] == all {
			m.toggleServer(s)
		}
	}
}

// toggleTask adds a task to the run or leaves it out, keeping the choice consistent with
// depends_on: leaving a task out also leaves out the tasks that need it, and adding a task
// also adds what it needs. The server is selected while any of its tasks are.
func (m *serverSelectionModel) toggleTask(s gorun.Server, task string) {
	if m.skipped[s.Name] == nil {
		m.skipped[s.Name] = map[string]bool{}
	}
	skipped := m.skipped[s.Name]

	deps := map[string][]string{}
	for _, t := range s.Tasks {
		deps[t.Name] = t.DependsOn
	}

	if skipped[task] {
		// add the task and, transitively, its dependencies
		var include func(string)
		include = func(name string) {
			if !skipped[name] {
				return
			}
			delete(skipped, name)
			for _, dep := range deps[name] {
				include(dep)
			}
		}
		include(task)
		m.selected[s.Name] = true
		return
	}

	// leave the task out and, transitively, every task depending on it
	var exclude func(string)
	exclude = func(name string) {
		if skipped[name] {
			return
		}
		skipped[name] = true
		for _, t := range s.Tasks {
			if slices.Contains(t.DependsOn, name) {
				exclude(t.Name)
			}
		}
	}
	exclude(task)

	m.selected[s.Name] = m.countTasks(s) > 0
}

// setAllTasks ticks or unticks every task of a server. With all its tasks ticked the
// server is selected; with none, it is deselected, as when unticking them one by one.
func (m *serverSelectionModel) setAllTasks(s gorun.Server, on bool) {
	if on || len(s.Tasks) == 0 {
		delete(m.skipped, s.Name)
		m.selected[s.Name] = on
		return
	}

	skipped := map[string]bool{}
	for _, t := range s.Tasks {
		skipped[t.Name] = true
	}
	m.skipped[s.Name] = skipped
	m.selected[s.Name] = false
}

// isOpen reports whether a row that opens and closes is open, and whether it is such a row: a
// section, a server's details, or its env vars or vars.
func (m serverSelectionModel) isOpen(row selectionRow) (open, folds bool) {
	s, _ := m.serverOfRow(row)
	switch row.kind {
	case rowHeader:
		return m.query != "" || row.item.name == "Groups" && m.groupsOpen || row.item.name == "Tags" && m.tagsOpen, selectable(row)
	case rowServer:
		return m.expanded[s.Name], true
	case rowEnv:
		return m.envOpen[s.Name], true
	case rowVars:
		return m.varsOpen[s.Name], true
	}
	return false, false
}

// setOpen opens or closes a row that folds.
func (m *serverSelectionModel) setOpen(row selectionRow, open bool) {
	s, _ := m.serverOfRow(row)
	switch {
	case row.kind == rowHeader && row.item.name == "Groups":
		m.groupsOpen = open
	case row.kind == rowHeader && row.item.name == "Tags":
		m.tagsOpen = open
	case row.kind == rowServer:
		m.expanded[s.Name] = open
	case row.kind == rowEnv:
		m.envOpen[s.Name] = open
	case row.kind == rowVars:
		m.varsOpen[s.Name] = open
	}
	m.buildRows()
}

// toggleRow picks or unpicks a server, group or tag, and opens or closes any other row.
func (m *serverSelectionModel) toggleRow(row selectionRow) {
	switch row.kind {
	case rowServer:
		s, _ := m.serverOfRow(row)
		m.toggleServer(s)
	case rowGroup, rowTag:
		m.toggleMembers(row)
	default:
		open, _ := m.isOpen(row)
		m.setOpen(row, !open)
	}
}

// filter rebuilds the match lists from the query, best matches first.
func (m *serverSelectionModel) filter() {
	query := strings.TrimSpace(m.query)
	m.matches = m.matches[:0]

	for i, s := range m.servers {
		if score, pos, ok := fuzzyMatch(query, s.Name); ok {
			m.matches = append(m.matches, serverMatch{index: i, score: score, field: matchName, positions: pos})
		} else if score, pos, ok := fuzzyMatch(query, s.Hostname); ok {
			m.matches = append(m.matches, serverMatch{index: i, score: score, field: matchHost, positions: pos})
		} else {
			// the best matching tag
			best := serverMatch{index: i, field: matchTag, tag: -1}
			for t, tag := range s.Tags {
				if score, pos, ok := fuzzyMatch(query, tag); ok && (best.tag < 0 || score > best.score) {
					best.score, best.tag, best.positions = score, t, pos
				}
			}
			if best.tag >= 0 {
				m.matches = append(m.matches, best)
			}
		}
	}

	// name matches rank above hostname matches, then tag matches; ties keep the config order
	slices.SortStableFunc(m.matches, func(a, b serverMatch) int {
		if a.field != b.field {
			return a.field - b.field
		}
		return b.score - a.score
	})

	matchItems := func(names []string) []itemMatch {
		items := []itemMatch{}
		for _, name := range names {
			if score, pos, ok := fuzzyMatch(query, name); ok {
				items = append(items, itemMatch{name: name, score: score, positions: pos})
			}
		}
		slices.SortStableFunc(items, func(a, b itemMatch) int { return b.score - a.score })
		return items
	}
	m.groupMatches = matchItems(m.groupNames)
	m.tagMatches = matchItems(m.tags)

	// start on the best matching server, or at the top when only groups or tags match
	m.rows = m.rows[:0]
	m.cursor = 0
	m.buildRows()
	if i := slices.IndexFunc(m.rows, func(row selectionRow) bool { return row.kind == rowServer }); i >= 0 {
		m.cursor = i
		m.followServer()
	}
}

// current returns the row under the cursor.
func (m serverSelectionModel) current() (gorun.Server, bool) {
	row, ok := m.currentRow()
	if !ok {
		return gorun.Server{}, false
	}
	return m.serverOfRow(row)
}

// countSelected is how many servers are selected.
func (m serverSelectionModel) countSelected() int {
	n := 0
	for _, s := range m.servers {
		if m.selected[s.Name] {
			n++
		}
	}
	return n
}

// chosen returns the servers to deploy to, in config order. Only servers that were
// explicitly selected run; with nothing selected, nothing runs. A server with tasks left
// out runs only the remaining tasks.
func (m serverSelectionModel) chosen() []gorun.Server {
	servers := []gorun.Server{}
	for _, s := range m.servers {
		if m.selected[s.Name] {
			servers = append(servers, m.withChosenTasks(s))
		}
	}
	return servers
}

// withChosenTasks limits the server's task list to the selected tasks. The choices keep
// every dependency of a selected task selected, so the pipeline is exactly these tasks.
func (m serverSelectionModel) withChosenTasks(s gorun.Server) gorun.Server {
	if len(m.skipped[s.Name]) == 0 {
		return s
	}

	s.TaskNames = []string{}
	tasks := []gorun.Task{}
	for _, t := range s.Tasks {
		if m.taskSelected(s.Name, t.Name) {
			s.TaskNames = append(s.TaskNames, t.Name)
			tasks = append(tasks, t)
		}
	}
	s.Tasks = tasks
	return s
}

// Init has nothing to load.
func (m serverSelectionModel) Init() tea.Cmd {
	return nil
}

// checkAllBundles checks every bundle the Tasks tab shows, or unchecks them if they are all
// checked already; with all false it unchecks every bundle.
func (m *serverSelectionModel) checkAllBundles(all bool) {
	if !all {
		clear(m.selectedBundles)
		m.applyBundles()
		return
	}
	var names []string
	for _, row := range m.tasks.rows {
		if name, ok := strings.CutPrefix(row.node.label, gorun.BundlePrefix); ok && row.depth == 0 {
			names = append(names, name)
		}
	}
	every := true
	for _, name := range names {
		every = every && m.selectedBundles[name]
	}
	for _, name := range names {
		m.selectedBundles[name] = !every
	}
	m.applyBundles()
}

// scroll moves the focused pane's cursor to the top or bottom, or by a page or half a page.
func (m *serverSelectionModel) scroll(act navAction) {
	page := max(m.layout().rows, 1)
	n := len(m.rows)
	if m.focus == paneTasks {
		n = len(m.taskRows())
	}
	delta := map[navAction]int{navTop: -n, navBottom: n, navPageUp: -page, navPageDown: page,
		navHalfUp: -max(page/2, 1), navHalfDown: max(page/2, 1)}[act]
	if m.focus == paneTasks {
		m.moveTaskCursor(delta)
	} else {
		m.moveCursor(delta)
	}
}

// selectAllServers ticks every server (with all of its tasks) so the whole
// deployment runs without the user selecting them one by one.
func (m *serverSelectionModel) selectAllServers() {
	for _, s := range m.servers {
		m.selected[s.Name] = true
		delete(m.skipped, s.Name)
	}
}

// View draws the picker, or the history tab.
func (m serverSelectionModel) View() tea.View {
	var v tea.View
	if m.quitting {
		return v
	}

	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	switch {
	case m.helpOpen:
		v.SetContent(m.helpView())
	case m.reviewing:
		v.SetContent(m.reviewView())
	case m.tab == tabHistory:
		v.SetContent(m.historyContent())
	case m.tab == tabTasks:
		v.SetContent(m.treeContent())
	default:
		v.SetContent(m.viewContent())
	}
	return v
}

// sectionHints are shown next to each section title, to say what selecting in it does.
var sectionHints = map[string]string{
	"Groups":  "pick a whole group at once",
	"Tags":    "pick every server with a tag",
	"Servers": "→ shows details",
}

// toggleColumn is the screen column of a server's ▸/▾, after the pane border, the pointer
// and the checkbox.
const toggleColumn = 7

// selectionLayout is where things are drawn on screen, so mouse clicks can be mapped back.
type selectionLayout struct {
	listTop   int // screen row of the first row of both panes
	offset    int // index into rows of the first row shown
	rows      int // how many rows fit in a pane
	leftWidth int // width of the servers pane, borders included; the tasks pane is the rest
	buttonY   int // screen row of the run button
}

// layout works out where each part of the picker goes for the window size.
func (m serverSelectionModel) layout() selectionLayout {
	// title, blank, status, pane top border | panes | pane bottom border, blank, buttons, blank, hints
	const above, below = 4, 5

	l := selectionLayout{listTop: above, rows: max(m.height-above-below, 3), leftWidth: m.width / 2}

	// keep the cursor in view, with the details and env vars under it that it can't
	// step onto, as far as they fit
	if len(m.rows) > l.rows {
		end := m.cursor
		for end+1 < len(m.rows) && !selectable(m.rows[end+1]) {
			end++
		}
		l.offset = min(max(end-l.rows+1, 0), m.cursor, len(m.rows)-l.rows)
	}

	l.buttonY = l.listTop + l.rows + 2
	return l
}

// statusLine is the line over the panes: what to do next, how much is picked, or the search.
func (m serverSelectionModel) statusLine() string {
	picked := m.countSelected()
	bundles := m.bundleSummary()
	if bundles != "" {
		bundles = " · " + bundles
	}
	var line string
	switch {
	case m.notice != "":
		line = skipStyle.Render(m.notice)
	case m.filtering || m.query != "":
		line = searchLine(m.query, m.filtering, fmt.Sprintf("%d of %d servers · %d picked%s", len(m.matches), len(m.servers), picked, bundles))
	case picked == 0:
		line = "Pick the servers to run on" + mutedStyle.Render("  "+plural(len(m.servers), "server")+bundles)
	default:
		tasks := 0
		for _, s := range m.chosen() {
			tasks += len(s.Tasks)
		}
		line = okStyle.Render(fmt.Sprintf("%d of %s picked", picked, plural(len(m.servers), "server"))) + mutedStyle.Render(" · "+plural(tasks, "task")+" to run"+bundles)
	}
	return truncateANSI(" "+line, m.width)
}

// runButton draws the button that runs the picked servers.
func (m serverSelectionModel) runButton() string {
	n := len(m.chosen())
	if n == 0 {
		return offButtonStyle.Render("▶ Run · pick a server first")
	}
	return runButtonStyle.Render("▶ Run on " + plural(n, "server"))
}

// runAllButton draws the button that runs every server.
func (m serverSelectionModel) runAllButton() string {
	return runAllButtonStyle.Render("▶ Run all")
}

// viewContent draws the picker: tabs, filter, the server and task panes, and the buttons.
func (m serverSelectionModel) viewContent() string {
	l := m.layout()

	lines := []string{m.titleLine(), "", m.statusLine()}

	left := paneBox("Servers", m.serverPaneLines(l, l.leftWidth-2), l.leftWidth, l.rows, m.focus == paneServers)
	right := paneBox(m.tasksPaneTitle(), m.tasksPaneLines(l.rows, m.width-l.leftWidth-2), m.width-l.leftWidth, l.rows, m.focus == paneTasks)
	for i := range left {
		lines = append(lines, left[i]+right[i])
	}

	hints := []hint{{"space", "pick"}, {"enter", "run"}, {"a", "pick all"}, {"/", "search"}, {"tab", "its tasks"}, {"→", "details"}, {"q", "quit"}, helpHint}
	if m.focus == paneTasks {
		hints = []hint{{"space", "on/off"}, {"enter", "run"}, {"a", "all on/off"}, {"tab", "back to servers"}, {"/", "search"}, {"q", "quit"}, helpHint}
	}
	if m.filtering {
		hints = searchHints
	}
	return strings.Join(append(lines, "", truncateANSI(m.runButton()+"  "+m.runAllButton(), m.width), "", hintLine(m.width, hints...)), "\n")
}

// serverPaneLines renders the visible rows of the servers pane, width cells wide at most.
func (m serverSelectionModel) serverPaneLines(l selectionLayout, width int) []string {
	if len(m.rows) == 0 {
		return []string{mutedStyle.Render("  Nothing matches. Press esc to clear the search.")}
	}

	nameWidth := 0
	for _, s := range m.servers {
		nameWidth = max(nameWidth, len([]rune(s.Name)))
	}

	lines := []string{}
	for i := l.offset; i < min(l.offset+l.rows, len(m.rows)); i++ {
		row := m.rows[i]

		// the pointer stays on the server whose tasks are shown, dimmed while the tasks
		// pane has the focus
		pointer := "  "
		if i == m.cursor {
			pointer = cursorStyle.Render("▶ ")
			if m.focus != paneServers {
				pointer = mutedStyle.Render("▶ ")
			}
		}

		var line string
		switch row.kind {
		case rowHeader:
			title := row.item.name
			if open, folds := m.isOpen(row); folds {
				title = foldMark(open) + " " + title
			}
			line = pointer + headerStyle.Render(title) + mutedStyle.Render("  "+sectionHints[row.item.name])
		case rowGroup, rowTag:
			line = pointer + m.itemLine(row)
		case rowDetail:
			line = detailIndent + mutedStyle.Render(fmt.Sprintf("%-*s", detailLabelWidth, row.label)) + row.value
		case rowEnv, rowVars:
			s, _ := m.serverOfRow(row)
			label, n := "Env vars", len(s.EnvVars)
			if row.kind == rowVars {
				label, n = "Vars", len(s.Vars)
			}
			open, _ := m.isOpen(row)
			line = pointer + detailIndent[2:] + mutedStyle.Render(foldMark(open)+" ") + label + mutedStyle.Render(fmt.Sprintf(" (%d)", n))
		case rowEnvVar, rowVarLine:
			line = detailIndent + "  " + row.value
		default:
			line = pointer + m.serverLine(row, nameWidth)
		}
		line = truncateANSI(line, width)
		if i == m.cursor && m.focus == paneServers {
			line = highlightSelectedRow(line, width)
		}
		lines = append(lines, line)
	}
	return lines
}

// serverLine renders a server row, after the pointer.
func (m serverSelectionModel) serverLine(row selectionRow, nameWidth int) string {
	match := m.matches[row.match]
	s := m.servers[match.index]

	check := checkbox(0, 1)
	if m.selected[s.Name] {
		check = checkbox(1, 1)
	}

	name := serverStyle.Render(s.Name)
	host := mutedStyle.Render(s.Address())
	switch match.field {
	case matchName:
		name = highlight(s.Name, match.positions, serverStyle)
	case matchHost:
		host = highlight(s.Address(), match.positions, mutedStyle)
	}
	name += strings.Repeat(" ", nameWidth-len([]rune(s.Name)))

	toggle := mutedStyle.Render(foldMark(m.expanded[s.Name]))

	tags := make([]string, 0, len(s.Tags))
	for t, tag := range s.Tags {
		if match.field == matchTag && t == match.tag {
			tags = append(tags, mutedStyle.Render("#")+highlight(tag, match.positions, mutedStyle))
		} else {
			tags = append(tags, mutedStyle.Render("#"+tag))
		}
	}

	line := fmt.Sprintf("%s %s %s  %s", check, toggle, name, host)
	if n := m.countTasks(s); n < len(s.Tasks) {
		line += "  " + skipStyle.Render(fmt.Sprintf("%d/%d tasks", n, len(s.Tasks)))
	}
	if len(tags) > 0 {
		line += "  " + strings.Join(tags, " ")
	}
	return line
}

// itemLine renders a group or tag, with how many of its servers are picked.
func (m serverSelectionModel) itemLine(row selectionRow) string {
	prefix := ""
	if row.kind == rowTag {
		prefix = "#"
	}
	name := mutedStyle.Render(prefix) + highlight(row.item.name, row.item.positions, serverStyle)

	n, total := m.countMembersSelected(row)
	return checkbox(n, total) + "   " + name + mutedStyle.Render(fmt.Sprintf("  %d/%s", n, plural(total, "server")))
}

// taskLine renders one of a server's tasks in the tasks pane, after the pointer.
func (m serverSelectionModel) taskLine(s gorun.Server, t gorun.Task) string {
	check, name := checkbox(0, 1), mutedStyle.Render(t.Name)
	if m.taskSelected(s.Name, t.Name) {
		check, name = checkbox(1, 1), t.Name
	}

	line := check + " " + name
	if t.Description != "" {
		line += mutedStyle.Render(" — " + t.Description)
	}
	if len(t.DependsOn) > 0 {
		line += mutedStyle.Render(" (after " + strings.Join(t.DependsOn, ", ") + ")")
	}
	if t.Rerun == gorun.RerunUnsafe {
		line += skipStyle.Render(" ⚠")
	}
	return line
}

// highlightQuery renders s with style, picking out each place that holds query, ignoring
// case, with matchStyle.
func highlightQuery(s, query string, style lipgloss.Style) string {
	pos := queryPositions(s, query)
	if pos == nil {
		return style.Render(s)
	}
	return highlight(s, pos, style)
}

// queryPositions are the rune indexes of s inside each place that holds query, ignoring case.
func queryPositions(s, query string) []int {
	q := []rune(strings.ToLower(strings.TrimSpace(query)))
	if len(q) == 0 {
		return nil
	}
	text := []rune(s)
	var pos []int
	for i := 0; i+len(q) <= len(text); {
		match := true
		for j, r := range q {
			if unicode.ToLower(text[i+j]) != r {
				match = false
				break
			}
		}
		if !match {
			i++
			continue
		}
		for j := range q {
			pos = append(pos, i+j)
		}
		i += len(q)
	}
	return pos
}

// highlight renders s with style, picking out the runes at positions with matchStyle.
func highlight(s string, positions []int, style lipgloss.Style) string {
	b := strings.Builder{}
	for i, r := range []rune(s) {
		if slices.Contains(positions, i) {
			b.WriteString(matchStyle.Render(string(r)))
		} else {
			b.WriteString(style.Render(string(r)))
		}
	}
	return b.String()
}

// runServerSelectionTUI lets the user pick servers to deploy to, from servers with their
// pipelines resolved, with cfg's tasks and bundles and past runs in their own tabs.
// It returns an error if the selection was cancelled.
func runServerSelectionTUI(cfg *gorun.Config, servers []gorun.Server) ([]gorun.Server, error) {
	st, stErr := store.Open(getHistoryDBPath())
	if stErr == nil {
		defer func() { _ = st.Close() }()
	}

	// slog output would corrupt the TUI; put it back for the run that follows
	previous := gorun.LogOutput()
	gorun.SetLogOutput(io.Discard)
	defer gorun.SetLogOutput(previous)
	defer drainTerminalInput()
	final, err := tea.NewProgram(newServerSelectionModel(cfg.Title, servers).withLists(cfg).withHistory(st, stErr), tea.WithEnvironment(append(os.Environ(), "SSH_TTY=1"))).Run()
	if err != nil {
		return nil, fmt.Errorf("error running server selection TUI: %w", err)
	}

	m := final.(serverSelectionModel)
	if m.editorOpened {
		if m.editorErr != nil {
			return nil, fmt.Errorf("edit task command file: %w", m.editorErr)
		}
		return nil, errTaskCommandEditorClosed
	}
	if !m.confirmed {
		return nil, errors.New("server selection cancelled")
	}

	if m.dryRun {
		cfg.CheckOnly, cfg.Force = true, false
	}
	return m.chosen(), nil
}

// helpKey handles a key while the help is open: the arrows and page keys scroll it, and any
// other key closes it.
func (m serverSelectionModel) helpKey(msg tea.KeyPressMsg) serverSelectionModel {
	last := max(len(m.helpContent())-m.height, 0)
	act, _ := new(keyChord).nav(msg.String())
	switch act {
	case navDown:
		m.helpOffset++
	case navUp:
		m.helpOffset--
	case navPageDown, navHalfDown:
		m.helpOffset += max(m.height/2, 1)
	case navPageUp, navHalfUp:
		m.helpOffset -= max(m.height/2, 1)
	case navBottom:
		m.helpOffset = last
	case navTop:
		m.helpOffset = 0
	default:
		m.helpOpen, m.helpOffset = false, 0
	}
	m.helpOffset = max(0, min(m.helpOffset, last))
	return m
}

// helpView is the part of the help that fits the screen, from helpOffset.
func (m serverSelectionModel) helpView() string {
	lines := m.helpContent()
	from := max(0, min(m.helpOffset, len(lines)-m.height))
	return strings.Join(lines[from:min(from+max(m.height, 1), len(lines))], "\n")
}

// helpContent lists the keys of the tab shown, then the ones every screen shares.
func (m serverSelectionModel) helpContent() []string {
	sections := []helpSection{
		{"Pick and run", []hint{
			{"space", "pick what is under the cursor: a server, a group, a tag or a task"},
			{"a", "pick everything shown, again for nothing"},
			{"n", "pick nothing"},
			{"enter", "run what is picked: it asks first, and offers a dry run"},
			{"A", "pick every server and run"},
			{"q, esc", "quit without running anything"},
		}},
		{"See more", []hint{
			{"→ / ←", "show / hide a server's details"},
			{"e / c, E / C", "the same for one server, or for all of them"},
			{"v", "list every server's tasks, or only the one under the cursor"},
			{"mouse", "click to pick, open or run, and scroll with the wheel"},
		}},
	}
	switch m.tab {
	case tabTasks:
		sections = []helpSection{{"Tasks and bundles", []hint{
			{"space", "check a bundle (@name): the servers you pick run it instead of their own tasks"},
			{"a / n", "check every bundle / none"},
			{"→ / ←", "open / close what is under the cursor"},
			{"e / c, E / C", "the same with everything in it, or with the whole list"},
			{"tab", "go to the details, where enter opens and closes a part"},
			{"ctrl+e", "edit the task's script file; gorun closes afterwards"},
			{"q, esc", "back to the servers"},
		}}}
	case tabHistory:
		sections = []helpSection{historyHelp}
	}
	lines := append([]string{m.titleLine(), ""}, helpLines(len(m.tabs()) > 1, sections...)...)
	return append(lines, hintLine(m.width, hint{"↑↓", "scroll"}, hint{"any other key", "closes this"}))
}

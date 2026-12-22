package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/store"
)

// Enter asks before anything runs, says what will run, and offers a dry run; esc goes back with
// the choices kept.
func TestPickerAsksBeforeRunning(t *testing.T) {
	m := newServerSelectionModel("test", pipelineServers())
	m = keys(m, "a", "enter")
	if !m.reviewing || m.confirmed {
		t.Fatalf("enter should ask first: reviewing=%v confirmed=%v", m.reviewing, m.confirmed)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Ready to run?", "10 tasks on 2 servers", "web-1", "greet → packages", "Dry run"} {
		if !strings.Contains(view, want) {
			t.Errorf("the question should show %q, got:\n%s", want, view)
		}
	}
	if m = keys(m, "esc"); m.reviewing || m.quitting || m.countSelected() != 2 {
		t.Fatalf("esc should go back with both servers still picked, got %d", m.countSelected())
	}

	run, cmd := send(keys(m, "enter"), keyMsg("enter"))
	if !run.confirmed || run.dryRun || cmd == nil {
		t.Errorf("enter again should run: confirmed=%v dryRun=%v", run.confirmed, run.dryRun)
	}
	dry, _ := send(keys(m, "enter"), keyMsg("d"))
	if !dry.confirmed || !dry.dryRun {
		t.Errorf("d should start a dry run: confirmed=%v dryRun=%v", dry.confirmed, dry.dryRun)
	}
	if all := keys(newServerSelectionModel("test", pipelineServers()), "A"); !all.reviewing || all.countSelected() != 2 {
		t.Error("A should pick every server and ask to run")
	}
}

// The question fits the screen however many servers are picked.
func TestReviewFitsTheScreen(t *testing.T) {
	servers := []gorun.Server{}
	for i := range 60 {
		servers = append(servers, gorun.Server{Name: "server" + strings.Repeat("x", i), Tasks: pipelineServers()[0].Tasks})
	}
	m := newServerSelectionModel("test", servers)
	m.width, m.height = 80, 24
	m = keys(m, "A")
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) > m.height || !strings.Contains(strings.Join(lines, "\n"), "more") {
		t.Errorf("the question is %d lines on a %d line screen", len(lines), m.height)
	}
	for _, line := range lines {
		if w := lipgloss.Width(line); w > m.width {
			t.Errorf("a line is %d wide, the screen is %d: %q", w, m.width, ansi.Strip(line))
		}
	}
}

// Plain letters do what the alt keys do, in the pane they are pressed in.
func TestPickerLetterKeys(t *testing.T) {
	m := newServerSelectionModel("test", pipelineServers())
	if m = keys(m, "a"); m.countSelected() != 2 {
		t.Fatalf("a should pick every server, got %d", m.countSelected())
	}
	if m = keys(m, "n"); m.countSelected() != 0 {
		t.Errorf("n should pick nothing, got %d", m.countSelected())
	}
	if m = keys(m, "e"); !m.expanded["web-1"] || m.expanded["web-2"] {
		t.Errorf("e should show web-1's details only, got %v", m.expanded)
	}
	if m = keys(m, "E", "C"); m.expanded["web-1"] || m.expanded["web-2"] {
		t.Errorf("C should hide every server's details, got %v", m.expanded)
	}
	if m = keys(m, "v"); !m.allTasks {
		t.Error("v should list every server's tasks")
	}
}

// The hints that don't fit are left out, but the last one, which leads to the rest, always shows.
func TestHintLineKeepsTheHelp(t *testing.T) {
	hints := []hint{{"space", "pick"}, {"enter", "run"}, {"a", "pick all"}, helpHint}
	if got := ansi.Strip(hintLine(100, hints...)); got != "space pick   enter run   a pick all   ? all keys" {
		t.Errorf("hints = %q", got)
	}
	if got := ansi.Strip(hintLine(26, hints...)); got != "space pick   ? all keys" {
		t.Errorf("narrow hints = %q", got)
	}
}

// failedRunStore is a history with an older good run and a newer one that failed on web-2.
func failedRunStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	for i, id := range []string{"good", "bad"} {
		state, stderr := gorun.TaskDone, ""
		if id == "bad" {
			state, stderr = gorun.TaskFailed, "sh: nginx: command not found"
		}
		recordEvent(ctx, st, gorun.ProcessStartedEvent{Type: "process_started", GorunUUID: id, Title: id, Servers: []string{"web-1", "web-2"}, StartedAt: time.Now().Add(time.Duration(i) * time.Minute)})
		recordEvent(ctx, st, gorun.TaskEvent{Type: "task", GorunUUID: id, Server: "web-1", Task: "install", State: gorun.TaskDone, Stdout: "fine"})
		recordEvent(ctx, st, gorun.TaskEvent{Type: "task", GorunUUID: id, Server: "web-2", Task: "install", State: state, ExitCode: 127, Stderr: stderr})
	}
	return st
}

// The newest run is first, and opening a failed one goes straight to what went wrong.
func TestHistoryOpensOnTheFailure(t *testing.T) {
	m := newHistoryModel(failedRunStore(t))
	m.width, m.height = 120, 30
	step := func(msg tea.Msg) {
		for msg != nil {
			next, cmd := m.Update(msg)
			m, msg = next.(historyModel), nil
			if cmd != nil {
				msg = cmd()
			}
		}
	}
	step(m.loadRuns())
	if r, _ := m.runAtCursor(); r.ID != "bad" {
		t.Fatalf("the list should start on the newest run, got %q", r.ID)
	}
	step(keyMsg("enter"))
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"▶   ✗ install", "▸ web-1", "Exit code: 127", "nginx: command not found", "Likely fix:"} {
		if !strings.Contains(view, want) {
			t.Errorf("the failed task should be open and show %q, got:\n%s", want, view)
		}
	}
}

// Deleting a run asks first, and only y deletes it.
func TestHistoryAsksBeforeDeleting(t *testing.T) {
	st := failedRunStore(t)
	m := newHistoryModel(st)
	next, _ := m.Update(m.loadRuns())
	press := func(m tea.Model, key string) tea.Model {
		next, cmd := m.Update(keyMsg(key))
		if cmd != nil {
			next, _ = next.Update(cmd())
		}
		return next
	}
	next = press(next, "d")
	if view := ansi.Strip(next.View().Content); !strings.Contains(view, "Delete this run from the history?") {
		t.Fatalf("d should ask first, got:\n%s", view)
	}
	if next = press(next, "enter"); len(next.(historyModel).runs) != 2 {
		t.Fatal("any key but y should keep the run")
	}
	next = press(press(next, "d"), "y")
	if runs := next.(historyModel).runs; len(runs) != 1 || runs[0].ID != "good" {
		t.Errorf("y should delete the newest run, left %+v", runs)
	}
}

// A click on the Tasks tab moves to a row, and a click on a bundle's box checks it.
func TestPickerTasksTabMouse(t *testing.T) {
	cfg := loadList(t)
	m := newServerSelectionModel("t", pipelineServers()).withLists(&cfg)
	m = press(m, "shift+tab")
	click := func(x, row int) {
		next, _ := m.Update(tea.MouseClickMsg{X: x, Y: treeListTop + row, Button: tea.MouseLeft})
		m = next.(serverSelectionModel)
	}
	click(12, 2)
	if m.tasks.cursor != 2 {
		t.Fatalf("a click should move to the third row, got %d", m.tasks.cursor)
	}
	click(4, 0)
	if !m.selectedBundles["base"] {
		t.Error("a click on @base's box should check it")
	}
	click(12, 0)
	if !m.tasks.rows[0].node.expanded {
		t.Error("a click on the row under the cursor should open it")
	}
	// the first detail section of a task is its command, open to start with
	click(12, 6)
	n := m.tasks.current()
	if n == nil || n.task == nil {
		t.Fatalf("row 6 should be a task, got %+v", n)
	}
	m.tasks.View()
	click(60, n.task.sectionRows[0])
	if !m.tasks.detailFocus || n.task.isExpanded(0) {
		t.Error("a click on Command should close it and move to the details")
	}
}

func TestFriendlyTime(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.Local)
	for want, at := range map[string]time.Time{
		"today 08:30":           now.Add(-30 * time.Minute),
		"yesterday 23:00":       now.Add(-10 * time.Hour),
		"Sun 20 Dec 2026 09:00": now.AddDate(0, 0, -2),
	} {
		if got := friendlyTime(at, now); got != want {
			t.Errorf("friendlyTime = %q, want %q", got, want)
		}
	}
}

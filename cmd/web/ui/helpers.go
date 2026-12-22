package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/jenmud/gorun/internal/hints"
	"github.com/jenmud/gorun/internal/store"
)

// runCardClass frames a run: red when a task failed, a calm card while running.
func runCardClass(failed, finished bool) string {
	switch {
	case failed:
		return "overflow-hidden rounded-2xl border border-red-900/50 bg-red-950/10"
	case finished:
		return "overflow-hidden rounded-2xl border border-zinc-800 bg-zinc-900/40"
	default:
		return "overflow-hidden rounded-2xl border border-accent/30 bg-zinc-900/60 shadow-lg shadow-accent/5"
	}
}

// runStateLabel is the word on a run's badge.
func runStateLabel(p *ProcessState) string {
	switch {
	case !p.Finished && processHasFailed(p):
		return "failing"
	case !p.Finished:
		return "running"
	case p.Success:
		return "passed"
	default:
		return "failed"
	}
}

// runStateClass colours a run's badge.
func runStateClass(p *ProcessState) string {
	base := "rounded-full px-2.5 py-0.5 text-xs font-semibold ring-1 "
	switch {
	case !p.Finished && processHasFailed(p):
		return base + "bg-red-500/15 text-red-300 ring-red-500/40"
	case !p.Finished:
		return base + "bg-accent/20 text-violet-300 ring-accent/40"
	case p.Success:
		return base + "bg-emerald-500/15 text-emerald-300 ring-emerald-500/40"
	default:
		return base + "bg-red-500/15 text-red-300 ring-red-500/40"
	}
}

// progressClass colours a progress bar.
func progressClass(failed bool) string {
	if failed {
		return "h-full bg-red-500 transition-all"
	}
	return "h-full bg-accent transition-all"
}

// serverNameClass colours a server's name when one of its tasks failed.
func serverNameClass(failed bool) string {
	if failed {
		return "font-semibold text-red-400"
	}
	return "font-semibold text-zinc-100"
}

// processDuration is how long a finished run took.
func processDuration(p *ProcessState) string {
	return formatDuration(time.Duration(p.Duration))
}

// taskTiming shows a task's duration, or its state while it hasn't finished.
func taskTiming(t *TaskInfo) string {
	switch {
	case t.State == store.StateUnchanged:
		return "unchanged · " + formatDuration(time.Duration(t.Duration))
	case t.State == store.StateWouldRun && t.Duration >= int64(time.Millisecond):
		return "would run · " + formatDuration(time.Duration(t.Duration))
	case t.State == store.StateWouldRun:
		return "would run"
	case t.State == store.StateRunning && t.Phase == "check":
		return "checking"
	case t.State == store.StateRunning && t.Phase == "verify":
		return "verifying"
	case t.Duration > 0:
		return formatDuration(time.Duration(t.Duration))
	}
	return stateLabel(t.State)
}

// runCancelPath is the form target that stops a run.
func runCancelPath(uuid string) string {
	return "/runs/" + url.PathEscape(uuid) + "/cancel"
}

// rerunLabel says in words what a task's rerun setting means.
func rerunLabel(rerun string) string {
	if rerun == "unsafe" {
		return "Not safe to rerun"
	}
	return rerun
}

// flashClass styles the one-line message shown after an action.
func flashClass(bad bool) string {
	if bad {
		return "mb-4 rounded-lg border border-red-900/60 bg-red-950/30 px-4 py-2 text-sm text-red-200"
	}
	return "mb-4 rounded-lg border border-emerald-900/60 bg-emerald-950/30 px-4 py-2 text-sm text-emerald-200"
}

// runBadgeClass styles a run's status badge in the history list.
func runBadgeClass(state string) string {
	_, class := runBadge(state)
	return "rounded-full px-2.5 py-0.5 text-xs font-semibold ring-1 " + class
}

// runBadgeLabel is the word on a run's status badge in the history list.
func runBadgeLabel(state string) string {
	label, _ := runBadge(state)
	return label
}

// runPath is the detail page of a saved run.
func runPath(id string) string {
	return "/history/" + url.PathEscape(id)
}

// stopPath is the form target that marks a stale run stopped.
func stopPath(id string) string {
	return "/runs/" + url.PathEscape(id) + "/stop"
}

// canMarkStopped is whether a run is still shown as going, so it may be marked stopped by hand.
func canMarkStopped(r RunRow) bool {
	return r.State == "running" || r.State == "quiet"
}

// deletePath is the form target that removes a saved run.
func deletePath(id string) string {
	return "/runs/" + url.PathEscape(id) + "/delete"
}

// entityRowClass highlights a row the editor has changed but not saved yet.
func entityRowClass(pending string) string {
	switch pending {
	case "add":
		return "flex items-start gap-3 bg-emerald-950/20 px-4 py-3"
	case "remove":
		return "flex items-start gap-3 bg-red-950/20 px-4 py-3 opacity-60"
	case "edit":
		return "flex items-start gap-3 bg-amber-950/20 px-4 py-3"
	default:
		return "flex items-start gap-3 px-4 py-3"
	}
}

// pendingBadgeClass styles the add or remove badge on an unsaved row.
func pendingBadgeClass(pending string) string {
	if pending == "add" {
		return "rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase text-emerald-300 ring-1 ring-emerald-500/40"
	}
	if pending == "edit" {
		return "rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase text-amber-300 ring-1 ring-amber-500/40"
	}
	return "rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase text-red-300 ring-1 ring-red-500/40"
}

// inputClass styles text inputs and selects in the config editor.
func inputClass() string {
	return "w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-1.5 text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-accent focus:outline-none"
}

// addButtonClass styles the submit button of the add forms.
func addButtonClass() string {
	return "w-full rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 text-sm text-zinc-200 transition hover:bg-zinc-700"
}

// navClass styles a navigation tab, highlighting the current page.
// navTab is one of the tabs under a menu item that groups pages.
type navTab struct{ Key, Href, Label string }

// gorunfileTabs are the parts of the open Gorunfile, under the Gorunfile menu item.
var gorunfileTabs = []navTab{
	{"setup", "/setup", "Get started"},
	{"config", "/config", "Servers"},
	{"tasks", "/tasks", "Tasks"},
	{"bundles", "/bundles", "Bundles"},
	{"schedules", "/schedules", "Schedules"},
	{"catalog", "/catalog", "Library"},
	{"settings", "/config/settings", "Settings"},
	{"gorunfiles", "/gorunfiles", "All Gorunfiles"},
}

// checkTabs are the two checks, under the Check menu item.
var checkTabs = []navTab{
	{"lint", "/lint", "The Gorunfile (lint)"},
	{"doctor", "/doctor", "The servers (doctor)"},
}

// inSection reports whether the page active is one of tabs.
func inSection(tabs []navTab, active string) bool {
	return slices.ContainsFunc(tabs, func(t navTab) bool { return t.Key == active })
}

// sectionTabs is the row of tabs to show under the header on page active, if any. All
// Gorunfiles is there only when gorun keeps its Gorunfiles in the database.
func sectionTabs(ctx context.Context, active string) []navTab {
	switch {
	case inSection(checkTabs, active):
		return checkTabs
	case inSection(gorunfileTabs, active):
		if _, ok := storedName(ctx); ok {
			return gorunfileTabs
		}
		return gorunfileTabs[:len(gorunfileTabs)-1]
	}
	return nil
}

// sectionTabClass styles a tab under the header, underlined when it is the page shown.
func sectionTabClass(on bool) string {
	if on {
		return "-mb-px shrink-0 whitespace-nowrap border-b-2 border-accent px-3 pb-2 font-medium text-zinc-100"
	}
	return "-mb-px shrink-0 whitespace-nowrap border-b-2 border-transparent px-3 pb-2 text-zinc-400 hover:text-zinc-100"
}

func navClass(on bool) string {
	if on {
		return "rounded-md bg-zinc-800 px-3 py-1.5 font-medium text-zinc-100"
	}
	return "rounded-md px-3 py-1.5 text-zinc-400 transition hover:bg-zinc-800/60 hover:text-zinc-200"
}

// envPair is one environment variable, for listing them in order.
type envPair struct{ Key, Value string }

// envPairs sorts env vars by name.
func envPairs(env map[string]string) []envPair {
	out := make([]envPair, 0, len(env))
	for _, k := range slices.Sorted(maps.Keys(env)) {
		out = append(out, envPair{k, env[k]})
	}
	return out
}

// varsJSON shows vars as indented JSON, keys sorted.
func varsJSON(vars map[string]any) string {
	b, err := json.MarshalIndent(vars, "", "  ")
	if err != nil {
		return fmt.Sprint(vars)
	}
	return string(b)
}

// lineCount describes how long an output is.
func lineCount(s string) string {
	if s == "" {
		return "none"
	}
	n := strings.Count(strings.TrimRight(s, "\n"), "\n") + 1
	if n == 1 {
		return "1 line"
	}
	return itoa(n) + " lines"
}

// taskLoad is the Datastar action that fetches a task's detail the first time it is opened.
func taskLoad(t TaskView) string {
	q := url.Values{"server": {t.Server}, "name": {t.Name}, "el": {t.ID}}
	return "@get('/history/" + url.PathEscape(t.RunID) + "/task?" + q.Encode() + "')"
}

// exitClass colours an exit code: red for anything but zero.
func exitClass(code int) string {
	if code != 0 {
		return "font-mono text-red-300"
	}
	return "font-mono text-zinc-200"
}

// browsePath opens the Gorunfile picker at dir.
func browsePath(dir string) templ.SafeURL {
	return templ.SafeURL("/config/settings?" + url.Values{"dir": {dir}}.Encode() + "#load")
}

// pageEditPath opens a page with one of its items in its edit panel.
func pageEditPath(page, name string) templ.SafeURL {
	return templ.SafeURL(page + "?" + url.Values{"edit": {name}}.Encode())
}

// editPath opens the edit form for one entity on the config page.
func editPath(kind, name string) templ.SafeURL {
	return templ.SafeURL("/config/edit?" + url.Values{"kind": {kind}, "name": {name}}.Encode())
}

// filePath opens a file a task references.
func filePath(path string) templ.SafeURL {
	return templ.SafeURL("/file?" + url.Values{"path": {path}}.Encode())
}

// pickerFileClass styles a file in the picker, brighter when it looks like a Gorunfile.
func pickerFileClass(likely, current bool) string {
	base := "flex w-full items-center gap-2 px-3 py-1.5 text-left hover:bg-zinc-800/60 "
	switch {
	case current:
		return base + "bg-accent/10 text-zinc-100"
	case likely:
		return base + "text-zinc-100"
	default:
		return base + "text-zinc-500"
	}
}

// pickerIconClass colours a file's icon in the picker.
func pickerIconClass(likely bool) string {
	if likely {
		return "text-accent"
	}
	return "text-zinc-600"
}

// tailLines keeps the last n lines of s, where a failure usually explains itself.
func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// failureReason is the short explanation shown above a failed task's details.
func failureReason(t TaskView) string {
	if verifyFailed(t) {
		if out := strings.Join(hints.Tail(t.Verify.Stderr+"\n"+t.Verify.Stdout, 6), "\n"); out != "" {
			return out
		}
		return "The command worked, but the verify after it failed and printed nothing, so the change didn't take."
	}
	if t.Stderr != "" {
		return tailLines(t.Stderr, 6)
	}
	return "The task exited with code " + itoa(t.ExitCode) + " and printed nothing to stderr."
}

// taskViewLabel is the word for a task's state, "not run" when it never started.
func taskViewLabel(t TaskView) string {
	if t.NotRun {
		return "not run"
	}
	return stateLabel(t.State)
}

// taskViewIcon is the mark for a task's state, a dash when it never started.
func taskViewIcon(t TaskView) string {
	if t.NotRun {
		return "–"
	}
	return stateIcon(t.State)
}

// taskViewClass colours a task's state, dim when it never started.
func taskViewClass(t TaskView) string {
	if t.NotRun {
		return "text-zinc-600"
	}
	return stateClass(t.State)
}

// taskViewHint explains a task's state in a sentence.
func taskViewHint(t TaskView, serverErr bool) string {
	switch {
	case t.NotRun && serverErr:
		return "Did not run: its server could not be used."
	case t.NotRun:
		return "Did not run: the run ended before this task started."
	default:
		return hintFor(t.State)
	}
}

// notRunNote says how many of a failed server's tasks never ran.
func notRunNote(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "Its 1 task did not run."
	default:
		return "Its " + itoa(n) + " tasks did not run."
	}
}

// taskFilter is the text the Tasks filter box searches.
func taskFilter(t TaskCard) string {
	return strings.ToLower(strings.Join([]string{
		t.Name, t.Description, t.Details, t.Source, strings.Join(t.Badges, " "), t.CommandSource, t.Command,
		strings.Join(t.Copies, " "), t.Check, t.Verify, strings.Join(t.DependsOn, " "),
	}, " "))
}

// bundleFilter is the text the Bundles filter box searches.
func bundleFilter(b BundleCard) string {
	return strings.ToLower(strings.Join([]string{
		b.Name, b.Description, b.Source, strings.Join(b.Expanded, " "), strings.Join(b.UsedBy, " "),
	}, " "))
}

// runsOn shortens a long server list, so a task used everywhere stays readable.
func runsOn(servers []string) []string {
	const max = 8
	if len(servers) <= max {
		return servers
	}
	return append(slices.Clone(servers[:max]), "+"+itoa(len(servers)-max)+" more")
}

// runBundlePath opens the run page with a bundle ticked.
func runBundlePath(name string) templ.SafeURL {
	return templ.SafeURL("/run?" + url.Values{"bundle": {name}}.Encode())
}

// countLabel says how many entries a collapsed section holds.
func countLabel(n int) string {
	if n == 0 {
		return "none"
	}
	return itoa(n)
}

// foldAttrs gives a fold its data-key only when it has one: the live page reopens keyed sections
// after each update and would otherwise keep closing unkeyed ones.
func foldAttrs(key string) templ.Attributes {
	if key == "" {
		return templ.Attributes{}
	}
	return templ.Attributes{"data-key": key}
}

// taskHref opens the tasks page with the named task expanded.
func taskHref(name string) templ.SafeURL {
	return templ.SafeURL("/tasks#task-" + url.PathEscape(name))
}

// bundleHref opens the bundles page with the named bundle expanded. The name may be written
// as "@name", the form task lists use; the card's id has no "@".
func bundleHref(name string) templ.SafeURL {
	return templ.SafeURL("/bundles#bundle-" + url.PathEscape(strings.TrimPrefix(name, "@")))
}

// scheduleHref opens the schedules page at the named schedule.
func scheduleHref(name string) templ.SafeURL {
	return templ.SafeURL("/schedules#schedule-" + url.PathEscape(name))
}

// scheduleID is the id of a schedule's row on the schedules page, which scheduleHref links to.
func scheduleID(name string) string { return "schedule-" + name }

// refHref links a task, or a "@bundle" reference, to its page.
func refHref(ref string) templ.SafeURL {
	if name, ok := strings.CutPrefix(ref, "@"); ok {
		return bundleHref(name)
	}
	return taskHref(ref)
}

// shortCommit is a commit hash as people read it: its first 12 characters.
func shortCommit(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

// formatBytes shows a size the way scp does: 1024-based, with one decimal from KB up.
func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTP"[exp])
}

// copyName is the file a copy writes, without its directory.
func copyName(c *CopyInfo) string { return path.Base(c.File) }

// copyPercent is a copy's progress as a whole percentage, e.g. "43%".
func copyPercent(c *CopyInfo) string { return itoa(int(c.Percent)) + "%" }

// copyWidth is the CSS width of a copy's progress bar.
func copyWidth(c *CopyInfo) string { return fmt.Sprintf("width: %.1f%%", c.Percent) }

// copySizes is "440.0 MB / 1.0 GB · 12.3 MB/s".
func copySizes(c *CopyInfo) string {
	s := formatBytes(c.Bytes) + " / " + formatBytes(c.Total)
	if c.BytesPerSecond > 0 {
		s += " · " + formatBytes(int64(c.BytesPerSecond)) + "/s"
	}
	return s
}

// stepSummary is a check or verify's exit code and duration, e.g. "exit 1 · 12ms".
func stepSummary(s *store.Step) string {
	return "exit " + itoa(s.ExitCode) + " · " + formatDuration(time.Duration(s.Duration))
}

// foldKey keys one of a step's folds, so it stays open across live updates; "" for none.
func foldKey(key, part string) string {
	if key == "" {
		return ""
	}
	return key + "/" + part
}

// planCheck is the check a task will run, as its plan describes it.
func planCheck(t *TaskInfo) string {
	check := t.CheckCmd
	if t.CheckCopies {
		check = strings.TrimSuffix("compare copies (md5); "+check, "; ")
	}
	return check
}

// inPhase reports whether a task is running the given phase: check, run or verify.
func inPhase(t *TaskInfo, phase string) bool {
	return t.State == store.StateRunning && t.Phase == phase
}

// cardCheck is a task card's check: its command, with the copy comparison first when it has one.
func cardCheck(t TaskCard) string {
	if !t.CheckCopies {
		return t.Check
	}
	return strings.TrimSuffix("compare copies (md5); "+t.Check, "; ")
}

// copiesHint sums up a task's copies beside their heading: how many, and when they run.
func copiesHint(copies []string) string {
	n := "1 file or folder"
	if len(copies) != 1 {
		n = fmt.Sprintf("%d files or folders", len(copies))
	}
	return n + ", copied to the server before the command runs"
}

// inlineCopiesNote says a task's inline-text copies are kept, as the form can't show them.
func inlineCopiesNote(n int) string {
	if n == 1 {
		return "Plus 1 copy of inline text or marked raw, kept as it is (edit it in the file)."
	}
	return fmt.Sprintf("Plus %d copies of inline text or marked raw, kept as they are (edit them in the file).", n)
}

// copiesSummary says how many files a task copies, for its folded section.
func copiesSummary(e EditFields) string {
	n := e.InlineCopies
	for _, l := range strings.Split(e.Copies, "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	switch n {
	case 0:
		return "none"
	case 1:
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// varsSummary counts a task's vars and env vars, for its folded section.
func varsSummary(e EditFields) string {
	count := func(toml string) int {
		n := 0
		for _, l := range strings.Split(toml, "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") && strings.Contains(l, "=") {
				n++
			}
		}
		return n
	}
	v, env := count(e.Vars), count(e.EnvVars)
	if v+env == 0 {
		return "none"
	}
	return fmt.Sprintf("%d vars, %d env vars", v, env)
}

// cardNames are the names of the tasks on the Tasks page, sorted.
func cardNames(cards []TaskCard) []string {
	names := make([]string, 0, len(cards))
	for _, c := range cards {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	return names
}

// taskTargets are the tasks among a page's targets, leaving out @bundles.
func taskTargets(targets []string) []string {
	var names []string
	for _, t := range targets {
		if !strings.HasPrefix(t, "@") {
			names = append(names, t)
		}
	}
	slices.Sort(names)
	return names
}

// others is names without self, since a task can't depend on itself.
func others(names []string, self string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == self })
}

// commandHint says where a task's own command runs: everywhere, or only where it has no part.
func commandHint(e EditFields) string {
	if hasParts(e.Parts) {
		return "Runs on servers whose distribution has no part of its own below."
	}
	return "Runs on each server, in its shell."
}

func hasParts(parts []DistroPart) bool {
	return slices.ContainsFunc(parts, DistroPart.Has)
}

// partsSummary names the families a task has its own part for.
func partsSummary(parts []DistroPart) string {
	var names []string
	for _, p := range parts {
		if p.Has() {
			names = append(names, p.Label)
		}
	}
	if len(names) == 0 {
		return "none: every server runs the command above"
	}
	return strings.Join(names, " · ")
}

// partTask is the task's name in a part's table header, or a stand-in in an add form.
func partTask(name string) string {
	if name == "" {
		return "name"
	}
	return name
}

// joinNames lists names for a data attribute, comma separated.
func joinNames(names []string) string { return strings.Join(names, ",") }

// optionID is a Gorunfile table's anchor on the Help page.
func optionID(path string) string {
	if path == "" {
		return "top"
	}
	return strings.NewReplacer(".*", "", ".", "-").Replace(path)
}

// optionType says what a key takes, for the Help page.
func optionType(k TableKey) string {
	if len(k.Values) > 0 {
		return strings.Join(k.Values, " | ")
	}
	return map[string]string{
		"template": "text, a template", "tasks": "tasks and @bundles", "duration": `duration, e.g. "5m"`,
		"list": "list", "table": "table", "bool": "true | false", "int": "number", "string": "text",
	}[k.Type]
}

// pickTitle says what ticking a run on the History page does, or why it can't be ticked.
func pickTitle(r RunRow) string {
	switch r.State {
	case "running":
		return "Still going: it can be deleted once it finishes"
	case "quiet":
		return "No word from it for over an hour, so its program most likely stopped without finishing it: select it to delete it"
	case "stopped":
		return "Marked stopped by hand after it stopped reporting: select it to delete it"
	}
	return "Select this run to delete it"
}

// lastReported is when a run last sent an event, or its start when it sent none after.
func lastReported(r RunRow) time.Time {
	if r.LastEventAt.IsZero() {
		return r.StartedAt
	}
	return r.LastEventAt
}

// stoppedBy is " by name" for who marked a run stopped, or "" when nobody is named.
func stoppedBy(r RunRow) string {
	if r.MarkedStoppedBy == "" {
		return ""
	}
	return " by " + r.MarkedStoppedBy
}

// PageForKind is the page that lists things of kind (host, group, task, bundle, schedule), or "".
// Servers and server groups share the Servers page.
func PageForKind(kind string) string {
	switch kind {
	case "host", "group":
		return "/config"
	case "task", "bundle", "schedule":
		return "/" + kind + "s"
	}
	return ""
}

// PageKey is the section tab of the page that lists things of kind.
func PageKey(kind string) string {
	if p := PageForKind(kind); p != "" && p != "/config" {
		return p[1:]
	}
	return "config"
}

// unsavedOf is the rows with unsaved changes.
func unsavedOf(rows []EntityRow) []EntityRow {
	var out []EntityRow
	for _, r := range rows {
		if r.Pending != "" {
			out = append(out, r)
		}
	}
	return out
}

// settingsBack is the page to come back to after Save or Discard on the Servers or Settings page.
func settingsBack(settings bool) string {
	if settings {
		return "/config/settings"
	}
	return "/config"
}

// verifyFailed reports whether the task's command worked and the verify after it failed.
func verifyFailed(t TaskView) bool {
	return t.Verify != nil && t.Verify.ExitCode != 0 && t.ExitCode == 0
}

// failureTitle heads a failed task's error: which step failed, and its exit code.
func failureTitle(t TaskView) string {
	if verifyFailed(t) {
		return "Its verify failed with exit code " + itoa(t.Verify.ExitCode)
	}
	return "Failed with exit code " + itoa(t.ExitCode)
}

// taskFix is the likely fix for a failed task, as gorun why gives it, or "".
func taskFix(t TaskView) string {
	code, out := t.ExitCode, t.Stderr+"\n"+t.Stdout
	if verifyFailed(t) {
		code, out = t.Verify.ExitCode, t.Verify.Stderr+"\n"+t.Verify.Stdout
	}
	return hints.For(code, strings.Join(hints.Tail(out, 6), "\n"))
}

// againLabel is the button that runs a failed run again.
func againLabel(d RunDetailData) string {
	label := "Run again on the failed servers"
	if len(d.Again) == 1 {
		label = "Run again on " + d.Again[0].Name
	}
	if d.Summary.CheckOnly {
		label += " (check only)"
	}
	return label
}

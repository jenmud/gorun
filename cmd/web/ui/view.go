package ui

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jenmud/gorun/internal/store"
)

type noGorunfileKey struct{}

// WithoutGorunfile marks ctx for a web UI started without a Gorunfile. It shows only the Live
// and History pages, so the pages that need one are left out of the menu, and names that
// would link to them are drawn as plain text.
func WithoutGorunfile(ctx context.Context) context.Context {
	return context.WithValue(ctx, noGorunfileKey{}, true)
}

type storedKey struct{}

// WithStored marks ctx for a web UI on the Gorunfiles kept in its history database, with name
// the open one. The menu then links to the Gorunfiles page, and names the open one.
func WithStored(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, storedKey{}, name)
}

// storedName is the open stored Gorunfile, and whether ctx was marked by WithStored.
func storedName(ctx context.Context) (string, bool) {
	name, ok := ctx.Value(storedKey{}).(string)
	return name, ok
}

// Viewer is who is looking at a page, when the web UI has a login.
type Viewer struct {
	LoginOn bool   // changes need signing in
	User    string // who is signed in, or ""
	Admin   bool   // may manage users and models: an admin, or anyone while there is no login
	Users   bool   // the history database is open, so there are users to manage
	CanRun  bool   // signed in, so may start runs
	Proxy   bool   // signed in by an auth proxy, so there is no sign out here
	Path    string // the page, to come back to after signing in
	// The paths the guard treats specially, so the page can disable what the viewer may not
	// post to: OpenPosts anyone may, RunPaths need a signed-in user, AdminPaths an admin.
	OpenPosts, RunPaths, AdminPaths []string
}

type viewerKey struct{}

// WithViewer marks ctx with who is looking at the page, for the menu's sign in and the parts of
// a page that only an admin may use.
func WithViewer(ctx context.Context, v Viewer) context.Context {
	return context.WithValue(ctx, viewerKey{}, v)
}

func viewer(ctx context.Context) Viewer {
	v, _ := ctx.Value(viewerKey{}).(Viewer)
	return v
}

// canAdmin reports whether the viewer may manage users and the assistant's models.
func canAdmin(ctx context.Context) bool { return viewer(ctx).Admin }

// noGorunfile reports whether ctx was marked by WithoutGorunfile.
func noGorunfile(ctx context.Context) bool {
	no, _ := ctx.Value(noGorunfileKey{}).(bool)
	return no
}

// ServerOption is a server the run page can pick.
type ServerOption struct {
	Name     string
	Address  string
	Tags     string
	Groups   string
	Local    bool
	Tasks    int
	Selected bool
}

// TaskOption is a task the run page can pick.
type TaskOption struct {
	Name        string
	Description string
	Details     string
	Rerun       string
	Local       bool
}

// RunPageData is everything the run page shows.
type RunPageData struct {
	Servers  []ServerOption
	Tasks    []TaskOption
	Bundles  []BundleOption
	NATSOK   bool
	Flash    string
	FlashBad bool
	Path     string
	NoTasks  []string // the ticked servers a run was refused for, as they list no tasks
}

// LivePageData is what the live page shows: the recent runs and what is running now.
type LivePageData struct {
	Dashboard DashboardState
	SetupHint bool // the Gorunfile has no SSH server yet, so offer the Get started wizard
	Flash     string
	FlashBad  bool
}

// RunSteps is what the choices made on the run page would run: a card of steps for each server, or
// why nothing would.
type RunSteps struct {
	Servers []ServerSteps
	Why     string
	Usual   time.Duration // how long the run usually takes, or 0 when that isn't known
}

// ServerSteps is the tasks a server runs, in order. Names holds several servers when there are many
// and these run the same.
type ServerSteps struct {
	Names    []string
	Local    bool
	Steps    []Step
	Parallel int           // how many steps may run at once
	Usual    time.Duration // how long they usually take, or 0 when that isn't known
}

// Step is one task a server runs.
type Step struct {
	Name, Description, Rerun string
	Usual                    time.Duration
	NeededBy                 string // the task that brought this one in, when it wasn't asked for itself
}

// BundleOption is a bundle the run page can run.
type BundleOption struct {
	Name        string
	Description string
	Tasks       int // tasks it expands to
	Selected    bool
}

// RunRow is one row of the history list.
type RunRow struct {
	ID         string
	Title      string
	Hostname   string
	StartedAt  time.Time
	Duration   time.Duration
	State      string // running, quiet (stopped reporting), stopped (marked by hand), ok or failed
	Servers    int
	TotalTasks int
	Failed     int
	Skipped    int
	Schedule   string        // the schedule that started the run, or empty
	CheckOnly  bool          // a check-only run, which changed nothing
	Origin     *store.Origin // who started the run, where, and with what; nil for older runs
	// LastEventAt, MarkedStoppedAt and MarkedStoppedBy explain a run marked stopped by hand.
	LastEventAt     time.Time
	MarkedStoppedAt time.Time
	MarkedStoppedBy string
}

// MapPageData is everything the Map page shows. The servers' states come after, from /map/data.
type MapPageData struct {
	Loaded  bool // a Gorunfile is open
	History bool // the history is open, so there are states to show
	Servers int
	Areas   []MapArea
}

// MapArea is a server group on the map, or the servers in none when it has no name.
type MapArea struct {
	Name    string
	Servers []MapServer
	Also    []string // servers in this group that are drawn in another one, their first
}

// MapServer is a server on the map.
type MapServer struct {
	ServerOption
	GroupNames []string
	Distro     string
}

// HistoryPageData is everything the history list shows.
type HistoryPageData struct {
	Runs  []RunRow
	Flash string
}

// ServerBlock groups one server's tasks in a run.
type ServerBlock struct {
	Name     string
	Address  string
	Error    string // why the server couldn't run its tasks at all
	Failed   bool
	Duration time.Duration
	EnvVars  map[string]string
	Vars     map[string]any
	Tasks    []TaskView
}

// RunDetailData is everything the run detail page shows.
type RunDetailData struct {
	Run      store.RunDetail
	Summary  RunRow
	Servers  []ServerBlock
	Again    []AgainServer // the servers it failed on, to run again; empty when it can't
	AgainWhy string        // why it can't be run again from here
	Flash    string
	FlashBad bool
}

// AgainServer is a server a run failed on, and its tasks that didn't finish.
type AgainServer struct {
	Name  string
	Tasks []string
}

// EntityRow is one table, server, group, task or bundle, in the config editor.
type EntityRow struct {
	Name    string
	Detail  string
	Source  string
	Pending string // "", "add" or "remove"
}

// FileOption is a file an entity can be added to: its path, and a short label for it.
type FileOption struct {
	Path  string
	Label string
}

// BrowseEntry is one folder or file in the Gorunfile picker.
type BrowseEntry struct {
	Name   string
	Path   string
	Dir    bool
	Likely bool // named like a Gorunfile
}

// Browser is one folder of the Gorunfile picker, on the machine running gorun.
type Browser struct {
	Dir     string
	Parent  string // empty at the filesystem root
	Entries []BrowseEntry
	Err     string
}

// ConfigPageData is everything the config editor shows.
type ConfigPageData struct {
	NATS        NATSStatus
	Browser     Browser
	Path        string
	Files       []FileOption
	Servers     []EntityRow
	Groups      []EntityRow
	Tasks       []EntityRow
	Bundles     []EntityRow
	Schedules   []EntityRow
	Targets     []string // what a schedule can target: tasks, then @bundles
	Pending     []string
	Flash       string
	FlashBad    bool
	HasPending  bool
	Loaded      bool
	EditingKind string // kind of entity being edited (e.g. "task")
	EditingName string // name of entity being edited
	Edit        EditFields
	Model       string // the model the task generator asks, as the page names it; empty hides it
	// Settings shows the Gorunfile's files, loading and importing, and NATS instead of the servers.
	Settings bool
	// Stored is set when the Gorunfile is kept in the history database, not as a file: it is
	// then named StoredName, has StoredVersions saved versions, and is imported into, not loaded
	Stored         bool
	StoredName     string
	StoredVersions int
}

// Unsaved is the changes made on the Servers page that are not saved yet, such as tasks the model
// wrote, shown on every page of the Gorunfile with Save and Discard. Rows are the page's own
// kind's, to review: Edit and Remove act on the unsaved version.
type Unsaved struct {
	Changes []string
	Rows    []EntityRow
	Kind    string // host, task, bundle or schedule: what Rows are
	Back    string // the page, to come back to after Save or Discard
}

// GorunfilesPageData is the list of Gorunfiles kept in the history database.
type GorunfilesPageData struct {
	Flash    string
	FlashBad bool
	Open     string // the one open now
	Items    []StoredGorunfileRow
}

// StoredGorunfileRow is one Gorunfile kept in the history database.
type StoredGorunfileRow struct {
	Name     string
	Versions int
	SavedAt  time.Time
	Shares   []string // the stored Gorunfiles it includes, sharing their tasks and bundles
	SharedBy []string // the stored Gorunfiles that include it
}

// AssistantPageData is the chat page.
type AssistantPageData struct {
	Model    string // the model, as the page names it
	Private  bool   // the model runs on this machine
	Host     string // where a model that isn't private runs
	CanAdd   bool   // a Gorunfile is loaded, so tasks can be added
	Files    []FileOption
	Servers  []string // the servers the tasks' checks can be tried on
	RunID    string   // the run the chat starts on, if any
	RunTitle string
	Stats    AssistantStats
	Models   *ModelsData  // the built-in model's models; nil with a model server
	Provider ProviderData // who answers, for an admin to change
	CPU      CPUData      // whether the built-in model runs on the CPU only
	// Capturing is set when answers are kept for training, which the page says
	Capturing bool
}

// ProviderData is the Assistant page's form for who answers: the built-in model, Claude, or an
// OpenAI-compatible API. The API key itself is never sent to the page.
type ProviderData struct {
	Kind, URL, Model string
	HasKey           bool // a key is set; an empty key field keeps it
	KeyFromEnv       bool // Claude's key comes from ANTHROPIC_API_KEY
	Saved            bool // picked on this page, rather than from gorun's environment
	CanSave          bool // the history database is open, so the choice survives a restart
}

// ModelsData is the Assistant page's list of downloaded models and the one in use.
type ModelsData struct {
	Rows     []ModelRow
	Download *ModelDownload // the download from Hugging Face going on or just over, if any
	Error    string         // why the last action failed
	// Retry, when set, offers to do the refused action anyway: it was refused because someone
	// was using the assistant
	Retry *ModelRetry
}

// ModelRetry is a model action to try again, regardless of who is using the assistant.
type ModelRetry struct {
	Action, Name, Label string
}

// ModelRow is one model the assistant can use: gorun's own, or a downloaded GGUF file.
type ModelRow struct {
	Name    string // its file name; "" for gorun's own model
	Label   string // what the page calls it
	Size    string // "" when it isn't downloaded yet
	InUse   bool   // questions go to it
	Loaded  bool   // it is in memory now
	Builtin bool   // gorun's own model, which can't be deleted
}

// ModelDownload is how a download from Hugging Face is going.
type ModelDownload struct {
	Repo, File, Status, Error string
	Running, Done             bool
}

// HubResults is a Hugging Face search, or one repository's files, for the Assistant page.
type HubResults struct {
	Query  string
	Models []HubModelRow
	Repo   *HubModelRow // set when listing one repository's files
	Files  []HubFileRow
	Error  string
}

// HubModelRow is a model repository on Hugging Face.
type HubModelRow struct {
	ID, License, Downloads string
	Permissive             bool // Apache 2.0 or MIT, like gorun's own model
	Gated                  bool // needs a Hugging Face login to download
}

// HubFileRow is one GGUF file of a repository.
type HubFileRow struct {
	Name, Size string
	Have       bool // a model with its file name is downloaded already
}

// AssistantStats describes the assistant's model: where it runs and how it is doing.
type AssistantStats struct {
	State string // one line: not downloaded, loaded on the GPU, and so on
	Tone  string // "good", "warn" or "" for the state's colour
	Rows  []StatRow
}

// StatRow is one fact in AssistantStats.
type StatRow struct {
	Label, Value, Note string
}

// EditFields are the current values the edit form starts from.
type EditFields struct {
	Hostname, Groups, Tags, SSHUser, IdentityFile string
	Distro                                        string // a server's distro setting
	Cmd, Description, Tasks                       string
	Check, Verify                                 string
	Vars, EnvVars                                 string // TOML, one name = value per line
	Raw                                           string // the whole item as TOML, for raw mode
	Copies, DependsOn, Timeout, Retries           string // copies one per line, "src -> dst"
	InlineCopies                                  int    // inline-text copies, kept as they are
	Sudo, Local, CheckCopies                      bool
	Watch                                         bool         // a bundle's watch
	WatchCron, WatchZone                          string       // when it is checked, as written
	Parts                                         []DistroPart // a task's per-distribution parts, every family
	Target, Cron, At, Timezone, Missed            string
}

// kindLabel names an entity kind for headings.
func kindLabel(kind string) string {
	switch kind {
	case "host":
		return "server"
	case "group":
		return "server group"
	}
	return kind
}

// formatDuration renders a duration compactly for the UI, such as 1m02s or 340ms.
func formatDuration(d time.Duration) string {
	switch {
	case d <= 0:
		return "—"
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	default:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
}

// stateLabel names a task state for the UI.
func stateLabel(state int) string {
	switch state {
	case store.StatePending:
		return "pending"
	case store.StateRunning:
		return "running"
	case store.StateDone:
		return "done"
	case store.StateFailed:
		return "failed"
	case store.StateSkipped:
		return "skipped"
	case store.StateUnchanged:
		return "unchanged"
	case store.StateWouldRun:
		return "would run"
	default:
		return "unknown"
	}
}

// stateIcon is the one-character mark the TUI uses for a task state.
func stateIcon(state int) string {
	switch state {
	case store.StateRunning:
		return "●"
	case store.StateDone:
		return "✓"
	case store.StateFailed:
		return "✗"
	case store.StateSkipped:
		return "⊘"
	case store.StateUnchanged:
		return "="
	case store.StateWouldRun:
		return "~"
	default:
		return "○"
	}
}

// stateClass colours a task state.
func stateClass(state int) string {
	switch state {
	case store.StateRunning:
		// it pulses, so a long task shows it is still working
		return "text-accent animate-pulse"
	case store.StateDone:
		return "text-emerald-400"
	case store.StateFailed:
		return "text-red-400"
	case store.StateSkipped:
		return "text-amber-400"
	case store.StateUnchanged:
		return "text-indigo-400"
	case store.StateWouldRun:
		return "text-amber-300"
	default:
		return "text-zinc-500"
	}
}

// runBadge describes a run's state in a badge.
func runBadge(state string) (label, class string) {
	switch state {
	case "running":
		return "running", "bg-accent/20 text-accent-300"
	case "quiet":
		return "stopped reporting", "bg-amber-500/10 text-amber-300"
	case "stopped":
		return "stopped · stale", "bg-orange-500/15 text-orange-300"
	case "failed":
		return "failed", "bg-red-500/15 text-red-300"
	default:
		return "passed", "bg-emerald-500/15 text-emerald-300"
	}
}

// hintFor returns the one-line hint shown under a task state, so people know what to do next.
func hintFor(state int) string {
	switch state {
	case store.StateDone:
		return "Finished. Open the output to see what it printed."
	case store.StateFailed:
		return "Failed. Open the output to see why, and check the exit code."
	case store.StateSkipped:
		return "Skipped because something it depends on failed."
	case store.StateUnchanged:
		return "Unchanged: its check found nothing to do, so its command didn't run."
	case store.StateWouldRun:
		return "Would run: this was a check-only run, and its check found something to do (or it has no check). Nothing was changed."
	case store.StateRunning:
		return "Running now. Output appears when it finishes."
	default:
		return "Waiting for its turn."
	}
}

// TaskView is one task in a saved run. Its command, output and variables are only Loaded
// when the task is opened, so large runs stay quick to show.
type TaskView struct {
	ID           string // element id the detail is patched into
	RunID        string
	Address      string
	Loaded       bool
	NotRun       bool // it never started: its server failed or the run ended first
	ServerFailed bool // its server could not be used
	store.TaskDetail
}

// Option is one labelled setting of a task.
type Option struct {
	Name  string
	Value string
}

// TaskCard is one task of the library, as the Tasks page shows it.
// FileRef is a file referenced by a task.
type FileRef struct {
	Type string // "cmd_file", or a copy's source: "copy → dst" or "template → dst"
	Path string
}

// TaskCard is everything the Tasks page shows for one task.
type TaskCard struct {
	Name          string
	Description   string
	Details       string
	Source        string
	Badges        []string // short flags such as sudo or local
	Average       time.Duration
	CommandSource string
	Command       string
	Copies        []string // what the task copies to the server before its command
	Check         string   // the check, run first; empty when the task has none
	CheckCopies   bool     // it compares its copies with the server's
	Verify        string   // the verify, run after the command
	Options       []Option
	DependsOn     []string
	InBundles     []string
	RunsOn        []string
	EnvVars       map[string]string
	ConfigVars    map[string]any
	Vars          map[string]any
	Files         []FileRef // files referenced by the task
}

// TasksPageData is everything the Tasks page shows.
type TasksPageData struct {
	Unsaved Unsaved
	Model   string   // the model that writes tasks, as the page names it; empty hides Generate
	Servers []string // to try generated tasks' checks on
	Tasks   []TaskCard
	Path    string
	Loaded  bool
	Notice  string
	Error   string

	// the add form's starters, the one picked, if any, and its file choices
	Starters []StarterLink
	Starter  *StarterForm
	Files    []FileOption

	// the task being edited, if any
	EditingName string
	Edit        EditFields

	// the edited one's changes across its stored Gorunfile's versions, newest first
	HistoryOf string
	History   []EntityChange
}

// BundleItem is one entry of a bundle: a task, or another bundle.
type BundleItem struct {
	Ref         string
	IsBundle    bool
	Description string
}

// BundleCard is one bundle, as the Bundles page shows it.
type BundleCard struct {
	Name        string
	Description string
	Source      string
	Items       []BundleItem
	Expanded    []string // every task it runs, nested bundles flattened
	Vars        map[string]any
	UsedBy      []string
	Watch       bool   // checked regularly
	WatchWhen   string // when, in words
}

// BundlesPageData is everything the Bundles page shows.
type BundlesPageData struct {
	Unsaved Unsaved
	Bundles []BundleCard
	Path    string
	Loaded  bool
	Notice  string
	Error   string

	// the add form's file choices and task suggestions, and the bundle being edited, if any
	Files       []FileOption
	Targets     []string
	EditingName string
	Edit        EditFields

	// the edited one's changes across its stored Gorunfile's versions, newest first
	HistoryOf string
	History   []EntityChange
}

// NATSStatus is how the web service reaches NATS, for the header and the Config page.
type NATSStatus struct {
	Mode        string // "embedded" (started by this web service), "external" or "off"
	URL         string // the server clients connect to
	ConfigPath  string // the config the embedded server was started with; empty for the defaults
	Connections int    // clients connected to the embedded server
	Reason      string // why NATS is off
}

// natsModeLabel says in words how NATS is reached.
func natsModeLabel(mode string) string {
	switch mode {
	case "embedded":
		return "embedded, started by gorun web"
	case "external":
		return "external, already running"
	}
	return "off"
}

// natsConfigLabel names the config an embedded server was started with.
func natsConfigLabel(path string) string {
	if path == "" {
		return "defaults (127.0.0.1:4222)"
	}
	return path
}

// SourcePageData is one file of the open Gorunfile, to edit as text.
type SourcePageData struct {
	Files   []FileOption // the files that can be edited: the root and its local and stored includes
	File    string
	Label   string
	Text    string
	Stored  bool // kept in the history database, so saving makes a new version
	Pending int  // unsaved changes on the Config page, which must be saved or dropped first
	Notice  string
	Error   string
}

// providerLabel names a provider kind for the Assistant page.
func providerLabel(kind string) string {
	switch kind {
	case "claude":
		return "Claude"
	case "openai":
		return "an OpenAI-compatible API"
	}
	return "the built-in model"
}

// providerURL is the URL field's value: only an OpenAI-compatible provider has one to change.
func providerURL(d ProviderData) string {
	if d.Kind == "openai" {
		return d.URL
	}
	return ""
}

// providerModel is the model field's value: the built-in model is picked in Models instead.
func providerModel(d ProviderData) string {
	if d.Kind == "builtin" {
		return ""
	}
	return d.Model
}

// keyPlaceholder says whether a key is set, without showing it.
func keyPlaceholder(d ProviderData) string {
	switch {
	case d.KeyFromEnv:
		return "from ANTHROPIC_API_KEY; type one to use it instead"
	case d.HasKey:
		return "set; leave empty to keep it"
	case d.Kind == "claude":
		return "sk-ant-…, or empty to use ANTHROPIC_API_KEY"
	}
	return "empty if the API needs none, such as a local Ollama"
}

// DistroPart is a task's part for one distribution family: what a server of that family runs
// instead of the task's own command, check and verify.
type DistroPart struct {
	Family, Label      string
	Cmd, Check, Verify string
}

// Has reports whether the part sets anything the form shows.
func (p DistroPart) Has() bool { return p.Cmd != "" || p.Check != "" || p.Verify != "" }

// distroChoices are the distributions a server's form offers, after "" for reading it from the
// server; current is added when it is another spelling gorun accepts, such as "centos".
func distroChoices(current string) []string {
	out := []string{"", "ubuntu", "debian", "rhel", "rocky", "almalinux", "fedora", "alpine", "arch"}
	if current != "" && !slices.Contains(out, current) {
		out = append(out, current)
	}
	return out
}

// distroChoiceLabel names a distribution in the server form's list.
func distroChoiceLabel(d string) string {
	switch d {
	case "":
		return "Detect it from the server"
	case "ubuntu":
		return "Ubuntu"
	case "debian":
		return "Debian"
	case "rhel":
		return "Red Hat Enterprise Linux"
	case "rocky":
		return "Rocky Linux"
	case "almalinux":
		return "AlmaLinux"
	case "fedora":
		return "Fedora"
	case "alpine":
		return "Alpine"
	case "arch":
		return "Arch"
	}
	return d
}

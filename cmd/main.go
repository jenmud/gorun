package main

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/term"
	_ "github.com/joho/godotenv/autoload"
	"go.opentelemetry.io/otel"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/history"
)

// version is set for releases with -ldflags "-X main.version=v1.2.3". Without it, buildVersion
// reports what Go recorded in the binary.
var version = ""

// buildVersion is the version gorun reports: the release's, else the module version Go stamps in
// the binary (go install ...@v1.2.3, or go build in a clone at a tag), else "devel" and the
// commit it was built from.
func buildVersion() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "devel"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	return develVersion(info.Settings)
}

// develVersion is "devel", the commit a build without a version came from, and "-dirty" when
// it had uncommitted changes.
func develVersion(settings []debug.BuildSetting) string {
	v, dirty := "devel", false
	for _, s := range settings {
		switch {
		case s.Key == "vcs.revision" && len(s.Value) >= 12:
			v += "-" + s.Value[:12]
		case s.Key == "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if dirty {
		v += "-dirty"
	}
	return v
}

// emptyGorunfile is the starting Gorunfile printed by gorun init --example.
//
//go:embed Gorunfile.empty
var emptyGorunfile string

// restoreStdout is replaced by init when the instrumented build needs to keep
// its startup logs out of the terminal. It is a no-op otherwise.
var restoreStdout = func() {}

func init() {
	if instrumentedBuild() {
		restoreStdout = redirectStdoutToLog()
	}

	// The OTELC build enables an OTLP exporter for every signal by default,
	// pointed at localhost:4318. Most gorun runs have no collector there, which
	// used to fill the TUI with "traces export: connection refused" errors.
	// This init runs before the generated SDK initializer in the same package,
	// so the environment below takes effect.
	configureOTELDefaults()

	// Keep help, version, completion and the example Gorunfile clean for the OTELC-instrumented
	// build even when the binary is invoked directly (no wrapper script).
	quiet := len(os.Args) > 1 && slices.Contains([]string{"help", "version", "completion", "__complete", "dump-tasks"}, os.Args[1])
	for _, a := range os.Args {
		quiet = quiet || slices.Contains([]string{"-example", "--example", "-help", "--help", "-h", "-version", "--version"}, a)
	}
	if quiet {
		_ = os.Setenv("OTEL_LOG_LEVEL", "error")
		_ = os.Setenv("OTEL_SDK_DISABLED", "true")
	}
}

// instrumentedBuild reports whether this binary was built with the OTELC tool.
func instrumentedBuild() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, dep := range info.Deps {
		if dep.Path == "go.opentelemetry.io/otelc" || strings.HasPrefix(dep.Path, "go.opentelemetry.io/otelc/") {
			return true
		}
	}
	return false
}

// configureOTELDefaults disables a signal's exporter unless the user asked for
// one, so the instrumented build stays quiet when no collector is configured.
func configureOTELDefaults() {
	if strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		return
	}

	for _, signal := range []string{"TRACES", "METRICS", "LOGS"} {
		if otelSignalConfigured(os.Getenv, signal) {
			continue
		}
		_ = os.Setenv("OTEL_"+signal+"_EXPORTER", "none")
	}
}

// otelSignalConfigured reports whether the environment configures an exporter
// for one signal (traces, metrics or logs), either through its own variables or
// the shared OTLP endpoint/protocol.
func otelSignalConfigured(getenv func(string) string, signal string) bool {
	for _, key := range []string{
		"OTEL_" + signal + "_EXPORTER",
		"OTEL_EXPORTER_OTLP_" + signal + "_ENDPOINT",
		"OTEL_EXPORTER_OTLP_" + signal + "_PROTOCOL",
		"OTEL_EXPORTER_OTLP_ENDPOINT",
		"OTEL_EXPORTER_OTLP_PROTOCOL",
	} {
		if getenv(key) != "" {
			return true
		}
	}
	return false
}

// stringSlice is a flag that can be given more than once.
type stringSlice []string

func (s *stringSlice) String() string { return strings.Join(*s, ",") }

// Set adds one more value.
func (s *stringSlice) Set(v string) error { *s = append(*s, v); return nil }

// options are the command line: the command, its arguments and its options.
type options struct {
	command                                              string   // "" is the picker
	names                                                []string // the command's arguments
	verbose, plain, live, force, all, example, noSSH     bool
	tasks, bundles, servers, exclude, tags, groups, adds stringSlice
	parallel                                             int
	parallelSet                                          bool // --parallel was given
	fileGiven                                            bool // -f was given, rather than found
	filename                                             string
	title, hosts, user, key, distro                      string
}

// session is what the terminal gorun runs in allows, and where its logs go.
type session struct {
	tui         bool   // draw the live view
	interactive bool   // the terminal reads keys as well as draws, which the pickers and trees need
	logPath     string // "" when the log file couldn't be opened
}

// fileArg is " -f PATH" when the Gorunfile was named with -f, for commands gorun suggests.
func (o *options) fileArg() string {
	if !o.fileGiven {
		return ""
	}
	return " -f " + o.filename
}

func main() {
	// Startup logs from the instrumented build have been sent to the log file;
	// take the terminal's stdout back before parsing flags or drawing the TUI.
	restoreStdout()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, os.Kill)
	defer cancel()
	defer flushTelemetry()

	version = buildVersion()
	o, err := parseCommandLine(os.Args[1:])
	checkUsage(err)
	if printCommand(ctx, o) {
		return
	}

	// find the Gorunfile, unless -f named one
	c, _ := lookupCommand(o.command)
	o.fileGiven = o.filename != ""
	if !o.fileGiven && c.file != noFile && !(o.command == "web" && o.live) {
		o.filename, _ = findGorunfile()
	}

	if o.command == "__complete" {
		os.Setenv("GORUN_SKIP_NATS", "1")
		names, err := completionNames(o.names[0], o.filename)
		check(err)
		for _, name := range names {
			fmt.Println(name)
		}
		return
	}

	if o.filename == "" && (c.file == needFile || o.command == "add" && len(o.names) > 0) {
		usageFatal(usageErrorf("no Gorunfile here or in a parent folder: gorun init writes one, and -f names another"))
	}

	stdoutTTY := term.IsTerminal(os.Stdout.Fd())
	s := session{tui: !o.plain && stdoutTTY, interactive: stdoutTTY && term.IsTerminal(os.Stdin.Fd())}
	// Set up logging before anything interactive starts, so the TUI, the
	// history view and the web server all keep library logs (including OTEL
	// export errors) out of the terminal.
	logPath, logFile := setupLogging(s.tui)
	s.logPath = logPath
	if logFile != nil {
		defer func() { _ = logFile.Close() }()
	}
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		log.Printf("opentelemetry: %v", err)
	}))

	if ownCommand(ctx, o, s) {
		return
	}

	slog.Info("parsing gorun file", slog.String("filename", o.filename))
	switch o.command {
	case "list", "doctor", "add", "dump-tasks":
		os.Setenv("GORUN_SKIP_NATS", "1") // they start no run to publish
	}
	gorun.StartNATS()
	fileCommand(ctx, cancel, o, s)
}

// printCommand runs the commands that only print, and reports whether o is one of them.
func printCommand(ctx context.Context, o *options) bool {
	switch o.command {
	case "version":
		fmt.Println(version)
	case "help":
		if len(o.names) == 0 {
			writeUsage(os.Stdout, o.all)
			return true
		}
		hc, ok := lookupCommand(o.names[0])
		if !ok {
			usageFatal(unknownCommand(o.names[0]))
		}
		writeCommandHelp(os.Stdout, hc)
	case "completion":
		script, err := completionScript(o.names[0])
		checkUsage(err)
		fmt.Print(script)
	case "pull-model":
		// one "what path" line each, which the Dockerfile reads to copy just these into the image
		libs, model, err := pullModel(ctx)
		check(err)
		fmt.Println("llama.cpp", libs)
		fmt.Println("model", model)
	case "init":
		if !o.example {
			return false
		}
		fmt.Print(emptyGorunfile)
	default:
		return false
	}
	return true
}

// ownCommand runs the commands that don't need the Gorunfile loaded, or load it themselves, and
// reports whether o is one of them.
func ownCommand(ctx context.Context, o *options, s session) bool {
	switch o.command {
	case "":
		if !s.interactive {
			if o.filename == "" {
				writeUsage(os.Stderr, false)
				exit(2)
			}
			usageFatal(usageErrorf("the picker needs a terminal: use gorun run (see gorun help run)"))
		}
		if o.filename != "" {
			return false
		}
		// a bare gorun with nothing to run: offer to write a Gorunfile
		in := bufio.NewReader(os.Stdin)
		answer, err := ask(in, os.Stdout, "No Gorunfile here or in a parent folder. Write one now? [Y/n]", "y")
		check(err)
		if !strings.HasPrefix(strings.ToLower(answer), "y") {
			fmt.Println("gorun help shows what gorun can do")
			return true
		}
		check(runInit(ctx, in, os.Stdout, "Gorunfile", initFlags{}, true))
	case "init":
		path := "Gorunfile"
		if len(o.names) > 0 {
			path = o.names[0]
		}
		check(runInit(ctx, os.Stdin, os.Stdout, path, initFlags{o.title, o.hosts, o.user, o.key, o.distro, o.adds}, s.interactive))
	case "why":
		check(whyCommand(ctx, o.filename))
	case "history":
		check(runHistoryTUI())
	case "secret":
		err := secretCommand(ctx, o.names)
		if errors.As(err, new(usageError)) {
			usageFatal(err)
		}
		check(err)
	case "web":
		if o.live && o.filename != "" {
			usageFatal(usageErrorf("gorun web --live shows only runs started elsewhere, so it takes no Gorunfile"))
		}
		runWeb(o, s)
	case "add":
		if len(o.names) > 0 {
			return false
		}
		entries, err := catalogList(o.distro)
		check(err)
		if s.interactive && !o.plain {
			check(runTreeTUI("Task library", "library", catalogTreeNodes(entries)))
		} else {
			printCatalog(os.Stdout, entries)
		}
	default:
		return false
	}
	return true
}

// fileCommand loads the Gorunfile and runs the commands that work on it.
func fileCommand(ctx context.Context, cancel context.CancelFunc, o *options, s session) {
	if o.command == "list" && len(o.names) > 0 && !slices.Contains(listKinds, o.names[0]) {
		msg := fmt.Sprintf("gorun list takes servers, tasks, bundles, groups or tags, not %q", o.names[0])
		if s := suggest(o.names[0], listKinds); len(s) > 0 {
			msg += fmt.Sprintf("; did you mean %s?", s[0])
		}
		usageFatal(usageError{msg})
	}

	cfg := &gorun.Config{UpdateIncludes: o.command == "update-includes", Origin: gorun.Origin{Version: version, Trigger: "cli"}, Secrets: savedSecret}
	o.checkFile(cfg.LoadFile(o.filename))
	switch o.command {
	case "update-includes":
		if len(cfg.Includes) == 0 {
			fmt.Println("no git includes")
		}
		for _, inc := range cfg.Includes {
			fmt.Printf("%s @ %s -> %s\n", inc.Source, inc.Ref, inc.Commit)
		}
		return
	case "add":
		var in io.Reader
		if s.interactive {
			in = os.Stdin
		}
		check(runAdd(in, os.Stdout, cfg, o.names, o.distro))
		return
	}
	// relative paths in the config are relative to the config file, not the working directory
	cfg.ResolvePaths(filepath.Dir(o.filename))

	dumpDir := ""
	if o.command == "dump-tasks" {
		dumpDir, o.names = o.names[0], o.names[1:]
	}
	if o.command == "run" || o.command == "check" || o.command == "dump-tasks" {
		tasks, bundles, err := resolveNames(cfg, o.names)
		checkUsage(err)
		if len(tasks) > 0 {
			for _, b := range bundles {
				tasks = append(tasks, gorun.BundlePrefix+b)
			}
			bundles = nil
		}
		o.tasks, o.bundles = tasks, bundles
	}
	selectedTasks, filtered := applySelection(cfg, o)

	switch o.command {
	case "doctor":
		if !doctorCommand(ctx, cfg, o, s.interactive) {
			exit(1)
		}
	case "list":
		listCommand(cfg, o, s.interactive, selectedTasks, filtered)
	case "dump-tasks":
		check(dumpTasks(cfg, dumpDir, runnable(cfg, o), selectedTasks))
	default:
		runCommand(ctx, cancel, cfg, o, s)
	}
}

// doctorCommand is gorun doctor. It reports whether the Gorunfile has no errors and every server
// is ready.
func doctorCommand(ctx context.Context, cfg *gorun.Config, o *options, interactive bool) bool {
	if !o.noSSH {
		ok, err := runDoctor(ctx, cfg, o, interactive)
		check(err)
		return ok
	}
	findings := cfg.Lint()
	if interactive && !o.plain && len(findings) > 0 {
		check(runTreeTUI(cfg.Title, "lint", lintTreeNodes(findings)))
	} else {
		printFindings(os.Stdout, findings)
	}
	return !gorun.LintHasErrors(findings)
}

// runnable is every server that has tasks to run, with those tasks. It checks every server's task
// list up front, so config mistakes such as an unknown task are reported before the TUI starts
// rather than lost inside it.
func runnable(cfg *gorun.Config, o *options) map[string]gorun.Server {
	servers, err := cfg.ServersPipeline()
	o.checkFile(err)
	maps.DeleteFunc(servers, func(_ string, s gorun.Server) bool { return len(s.Tasks) == 0 })
	return servers
}

// runCommand is gorun run and gorun check, and a bare gorun, which starts with the server picker
// so nothing is deployed without an explicit choice.
func runCommand(ctx context.Context, cancel context.CancelFunc, cfg *gorun.Config, o *options, s session) {
	servers := runnable(cfg, o)
	if o.command == "" {
		// the picker lists each server's resolved pipeline, so tasks can be left out
		choices := make([]gorun.Server, 0, len(cfg.Servers))
		for _, s := range cfg.Servers {
			if pipeline, ok := servers[s.Name]; ok {
				choices = append(choices, pipeline)
			}
		}
		selected, err := runServerSelectionTUI(cfg, choices)
		if errors.Is(err, errTaskCommandEditorClosed) {
			return
		}
		check(err)
		if len(selected) == 0 {
			fmt.Println("no servers selected")
			return
		}
		cfg.Servers = selected
	}

	if s.tui {
		cfg.Origin.Trigger = "tui"
		if err := runTUI(ctx, cancel, cfg, o.verbose); err != nil {
			if errors.Is(err, gorun.ErrTasksFailed) {
				fmt.Fprintf(os.Stderr, "gorun: %v; see why with: gorun why%s\n", err, o.fileArg())
			}
			exit(1)
		}
		return
	}

	// plain output: the plan, then a line per task as it finishes
	slog.Info("parsed config file")
	for _, server := range runnable(cfg, o) {
		names := make([]string, len(server.Tasks))
		for i, task := range server.Tasks {
			names[i] = task.Name
		}
		fmt.Printf("%s: %s\n", server.Name, strings.Join(names, " -> "))
	}

	printer := &plainPrinter{w: os.Stdout, verbose: o.verbose}
	cfg.OnEvent = printer.event
	if h, err := history.Open(getHistoryDBPath()); err == nil {
		defer func() { _ = h.Close() }()
		cfg.Recorder = h
	}
	stopAbortWatch := printer.watchAbort(ctx, notifyInterrupts, func() { os.Exit(130) })
	err := cfg.Run(ctx)
	stopAbortWatch()
	if err != nil {
		slog.Error("error executing tasks", slog.String("reason", err.Error()))
		if s.logPath != "" {
			err = fmt.Errorf("%w (logs: %s)", err, s.logPath)
		}
		if errors.Is(err, gorun.ErrTasksFailed) {
			err = fmt.Errorf("%w\nsee why with: gorun why%s", err, o.fileArg())
		}
		fatal(err)
	}
}

// notifyInterrupts returns a channel of further interrupts, for a second ctrl+c to force quit,
// and the func that stops delivering them.
func notifyInterrupts() (<-chan os.Signal, func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	return ch, func() { signal.Stop(ch) }
}

// applySelection applies --parallel, the tasks or bundles named, and the server filters to cfg. It
// returns the tasks selected, if any, and whether the servers were filtered.
func applySelection(cfg *gorun.Config, o *options) (selectedTasks []string, filtered bool) {
	if o.parallel < 0 {
		fatal(errors.New("parallel must be 0 or greater"))
	}
	if o.parallelSet {
		cfg.MaxParallel = o.parallel
	}
	cfg.Force, cfg.CheckOnly = o.force, o.command == "check"

	var err error
	switch {
	case len(o.bundles) > 0:
		selectedTasks, err = selectBundles(cfg, o.bundles...)
		checkUsage(err)
	case len(o.tasks) > 0:
		// A named task is run on every selected server even when it is not part
		// of that server's configured pipeline, so one-off tasks work on any host.
		selectedTasks, err = cfg.ExpandTaskPatterns(o.tasks...)
		checkUsage(err)
		for i := range cfg.Servers {
			cfg.Servers[i].TaskNames = slices.Clone(selectedTasks)
		}
		cfg.SelectedTasks = selectedTasks
	}

	filter := gorun.ServerFilter{Names: o.servers, Exclude: o.exclude, Tags: o.tags, Groups: o.groups}
	cfg.Servers, err = cfg.SelectServers(filter)
	checkUsage(err)
	return selectedTasks, !filter.IsZero()
}

// list shows one of gorun list's trees: a collapsible tree in a terminal, or print's plain
// output with --plain, when not interactive, or when there is nothing to browse.
func list(cfg *gorun.Config, o *options, interactive bool, kind string, nodes []*treeNode, print func()) {
	if !interactive || o.plain || len(nodes) == 0 {
		print()
		return
	}
	check(runTreeTUI(cfg.Title, kind, nodes))
}

// listKinds are what gorun list takes.
var listKinds = []string{"servers", "tasks", "bundles", "groups", "tags"}

// listCommand is gorun list, of everything or of the kind named.
func listCommand(cfg *gorun.Config, o *options, interactive bool, selectedTasks []string, filtered bool) {
	kind := ""
	if len(o.names) > 0 {
		kind = o.names[0]
	}
	switch kind {
	case "bundles":
		list(cfg, o, interactive, kind, bundleTreeNodes(cfg), func() { printBundles(os.Stdout, cfg) })
	case "tags":
		list(cfg, o, interactive, kind, tagTreeNodes(cfg, cfg.Servers, filtered), func() { printTags(os.Stdout, cfg, cfg.Servers, filtered) })
	case "groups":
		list(cfg, o, interactive, kind, groupTreeNodes(cfg, cfg.Servers, filtered), func() { printGroups(os.Stdout, cfg, cfg.Servers, filtered) })
	case "tasks":
		shown := shownTasks(cfg, o, selectedTasks, filtered)
		list(cfg, o, interactive, kind, taskTreeNodes(cfg, shown), func() { printTasks(os.Stdout, cfg, shown) })
	case "servers":
		servers := runnable(cfg, o)
		list(cfg, o, interactive, kind, serverTreeNodes(servers), func() { printServers(os.Stdout, servers) })
	default:
		listAll(os.Stdout, cfg, o, interactive, runnable(cfg, o), shownTasks(cfg, o, selectedTasks, filtered), filtered)
	}
}

// shownTasks is the tasks a selection would run, or nil to list every task.
func shownTasks(cfg *gorun.Config, o *options, selectedTasks []string, filtered bool) map[string]bool {
	if len(selectedTasks) == 0 && !filtered {
		return nil
	}
	shown := map[string]bool{}
	for _, server := range runnable(cfg, o) {
		for _, t := range server.Tasks {
			shown[t.Name] = true
		}
	}
	return shown
}

// listAll is gorun list: the servers, tasks, bundles, groups and tags, each a section of one tree,
// or printed one after another. A section with nothing in it is left out.
func listAll(w io.Writer, cfg *gorun.Config, o *options, interactive bool, servers map[string]gorun.Server, shown map[string]bool, filtered bool) {
	type section struct {
		name  string
		nodes []*treeNode
		print func(io.Writer)
	}
	sections := []section{
		{"Servers", serverTreeNodes(servers), func(w io.Writer) { printServers(w, servers) }},
		{"Tasks", taskTreeNodes(cfg, shown), func(w io.Writer) { printTasks(w, cfg, shown) }},
		{"Bundles", bundleTreeNodes(cfg), func(w io.Writer) { printBundles(w, cfg) }},
		{"Groups", groupTreeNodes(cfg, cfg.Servers, filtered), func(w io.Writer) { printGroups(w, cfg, cfg.Servers, filtered) }},
		{"Tags", tagTreeNodes(cfg, cfg.Servers, filtered), func(w io.Writer) { printTags(w, cfg, cfg.Servers, filtered) }},
	}
	sections = slices.DeleteFunc(sections, func(s section) bool { return len(s.nodes) == 0 })
	if interactive && !o.plain && len(sections) > 0 {
		roots := make([]*treeNode, len(sections))
		for i, s := range sections {
			roots[i] = &treeNode{label: s.name, detail: strconv.Itoa(len(s.nodes)), children: s.nodes, expanded: i == 0}
		}
		check(runTreeTUI(cfg.Title, "list", roots))
		return
	}
	for i, s := range sections {
		if i > 0 {
			fmt.Fprintln(w)
		}
		var b strings.Builder
		s.print(&b)
		fmt.Fprintf(w, "== %s ==\n%s\n", s.name, strings.TrimRight(b.String(), "\n"))
	}
}

// setupLogging sends logs to the log file so they don't clutter the terminal or
// corrupt a TUI. It returns the log path (empty when the file couldn't be
// opened) and the open file, if any.
func setupLogging(useTUI bool) (string, *os.File) {
	logPath := gorun.LogFilePath()
	logFile, err := gorun.OpenLogFile(logPath)
	if err == nil {
		log.SetOutput(logFile)
		gorun.SetLogOutput(logFile)
		return logPath, logFile
	}

	if useTUI {
		log.SetOutput(io.Discard)
		gorun.SetLogOutput(io.Discard)
	} else {
		fmt.Fprintf(os.Stderr, "gorun: can't open log file, logging to stderr: %v\n", err)
		gorun.SetLogOutput(os.Stderr)
	}

	return "", nil
}

// fatal prints err and exits.
func fatal(err error) {
	fmt.Fprintf(os.Stderr, "gorun: %v\n", err)
	exit(1)
}

// check exits with err, if there is one.
func check(err error) {
	if err != nil {
		fatal(err)
	}
}

// checkFile exits with err, if there is one, naming the Gorunfile.
func (o *options) checkFile(err error) {
	if err != nil {
		fatal(fmt.Errorf("%s: %w", o.filename, err))
	}
}

// usageFatal prints a command-line mistake and exits 2.
func usageFatal(err error) {
	fmt.Fprintf(os.Stderr, "gorun: %v\n", err)
	exit(2)
}

// checkUsage exits 2 with err, if there is one: a name on the command line that matches nothing.
func checkUsage(err error) {
	if err != nil {
		usageFatal(err)
	}
}

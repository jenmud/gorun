package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	_ "github.com/joho/godotenv/autoload"
	"go.opentelemetry.io/otel"
	"golang.org/x/term"

	"github.com/jenmud/gorun"
	web "github.com/jenmud/gorun/cmd/websrv"
	"github.com/jenmud/gorun/history"
	"github.com/jenmud/gorun/internal/llm"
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

// emptyGorunfile is the starting Gorunfile printed by -dump.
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

	// Keep -dump/-help/-version output clean for the OTELC-instrumented build
	// even when the binary is invoked directly (no wrapper script).
	for _, a := range os.Args {
		switch a {
		case "-dump", "--dump", "-dump-tasks", "--dump-tasks", "-help", "--help", "-h", "-version", "--version":
			_ = os.Setenv("OTEL_LOG_LEVEL", "error")
			_ = os.Setenv("OTEL_SDK_DISABLED", "true")
		}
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

// options are the command line flags. printUsage documents each one.
type options struct {
	verbose, plain, run, dump, version, serve, live, history, updateIncludes, force, checkOnly bool
	pullModel, lint, doctor, library, initFile, why, list, helpAll                             bool
	listTasks, listServers, listTags, listGroups, listBundles                                  bool
	tasks, bundles, servers, exclude, tags, groups                                             stringSlice
	parallel                                                                                   int
	parallelSet                                                                                bool // -parallel was given
	dumpTasksDir, complete, filename                                                           string
	title, hosts, user, key, distro                                                            string
	adds                                                                                       stringSlice
}

// lists reports whether a flag that only prints and exits was given.
func (o *options) lists() bool {
	return o.list || o.listTasks || o.listServers || o.listTags || o.listGroups || o.listBundles || o.dumpTasksDir != "" || o.lint || o.doctor || o.library || len(o.adds) > 0
}

// parseFlags reads the command line. Flags may come before or after the Gorunfile.
func parseFlags() *options {
	flag.CommandLine.Usage = printUsage
	return parseArgs(flag.CommandLine, os.Args[1:])
}

// parseArgs defines gorun's flags on fs and parses args with it.
func parseArgs(fs *flag.FlagSet, args []string) *options {
	o := &options{}
	for name, dst := range map[string]*bool{
		"v": &o.verbose, "plain": &o.plain, "run": &o.run, "r": &o.run, "dump": &o.dump, "version": &o.version,
		"serve": &o.serve, "web": &o.serve, "live": &o.live, "history": &o.history,
		"update-includes": &o.updateIncludes, "force": &o.force, "check": &o.checkOnly, "pull-model": &o.pullModel,
		"list-tasks": &o.listTasks, "list-servers": &o.listServers, "list-tags": &o.listTags,
		"list-groups": &o.listGroups, "list-server-groups": &o.listGroups, "list-bundles": &o.listBundles,
		"lint": &o.lint, "doctor": &o.doctor, "library": &o.library, "init": &o.initFile, "why": &o.why,
		"list": &o.list, "help-all": &o.helpAll,
	} {
		fs.BoolVar(dst, name, false, "")
	}
	for name, dst := range map[string]*stringSlice{
		"task": &o.tasks, "bundles": &o.bundles, "server": &o.servers,
		"exclude-server": &o.exclude, "tag": &o.tags, "group": &o.groups, "add": &o.adds,
	} {
		fs.Var(dst, name, "")
	}
	fs.IntVar(&o.parallel, "parallel", 0, "")
	fs.StringVar(&o.dumpTasksDir, "dump-tasks", "", "")
	fs.StringVar(&o.complete, "complete", "", "")
	fs.StringVar(&o.title, "title", "", "")
	fs.StringVar(&o.hosts, "hosts", "", "")
	fs.StringVar(&o.user, "user", "", "")
	fs.StringVar(&o.key, "key", "", "")
	fs.StringVar(&o.distro, "distro", "", "")
	_ = fs.Parse(args)

	o.filename = fs.Arg(0)
	// the flag package stops at the first positional argument, so parse again
	// to allow flags after the filename, e.g. `gorun Gorunfile --run -v`
	if fs.NArg() > 1 && !o.version && o.complete == "" && !o.dump {
		_ = fs.Parse(fs.Args()[1:])
	}
	fs.Visit(func(f *flag.Flag) { o.parallelSet = o.parallelSet || f.Name == "parallel" })
	return o
}

func main() {
	// Startup logs from the instrumented build have been sent to the log file;
	// take the terminal's stdout back before parsing flags or drawing the TUI.
	restoreStdout()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, os.Kill)
	defer cancel()
	defer flushTelemetry()

	version = buildVersion()
	o := parseFlags()
	switch {
	case o.version:
		fmt.Println(version)
		return
	case o.complete != "":
		os.Setenv("GORUN_SKIP_NATS", "1")
		names, err := completionNames(o.complete, o.filename)
		check(err)
		for _, name := range names {
			fmt.Println(name)
		}
		return
	case o.dump:
		fmt.Print(emptyGorunfile)
		return
	case o.helpAll:
		writeUsage(os.Stdout, true)
		return
	case o.pullModel:
		// one "what path" line each, which the Dockerfile reads to copy just these into the image
		libs, model, err := llm.Pull(ctx, llm.Dir(), os.Stderr)
		check(err)
		fmt.Println("llama.cpp", libs)
		fmt.Println("model", model)
		return
	}

	stdoutTTY := term.IsTerminal(int(os.Stdout.Fd()))
	useTUI := !o.plain && stdoutTTY
	// the server picker needs to read keys as well as draw
	interactive := stdoutTTY && term.IsTerminal(int(os.Stdin.Fd()))

	// Set up logging before anything interactive starts, so the TUI, the
	// history view and the web server all keep library logs (including OTEL
	// export errors) out of the terminal.
	logPath, logFile := setupLogging(useTUI)
	if logFile != nil {
		defer func() { _ = logFile.Close() }()
	}
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		log.Printf("opentelemetry: %v", err)
	}))

	switch {
	case o.history:
		check(runHistoryTUI())
		return
	case o.why:
		check(whyCommand(ctx, o.filename))
		return
	case o.initFile:
		path := o.filename
		if path == "" {
			path = "Gorunfile"
		}
		check(runInit(ctx, os.Stdin, os.Stdout, path, initFlags{o.title, o.hosts, o.user, o.key, o.distro, o.adds}, interactive))
		return
	case o.library:
		entries, err := catalogList(o.distro)
		check(err)
		if interactive && !o.plain {
			check(runTreeTUI("Task library", "library", catalogTreeNodes(entries)))
		} else {
			printCatalog(os.Stdout, entries)
		}
		return
	case o.serve && o.live && o.filename != "":
		fatal(errors.New("-live shows only runs started elsewhere, so it takes no Gorunfile"))
	case o.serve:
		web.Version = version
		web.Run(o.filename, logPath, o.live)
		return
	case o.live:
		fatal(errors.New("-live goes with -serve: gorun -serve -live"))
	case o.filename == "":
		printUsage()
		exit(1)
	}

	slog.Info("parsing gorun file", slog.String("filename", o.filename))
	if o.lists() {
		os.Setenv("GORUN_SKIP_NATS", "1")
	}
	gorun.StartNATS()

	inFile := func(err error) { // check, naming the Gorunfile
		if err != nil {
			fatal(fmt.Errorf("%s: %w", o.filename, err))
		}
	}
	cfg := &gorun.Config{UpdateIncludes: o.updateIncludes, Origin: gorun.Origin{Version: version, Trigger: "cli"}}
	inFile(cfg.LoadFile(o.filename))
	if o.updateIncludes {
		if len(cfg.Includes) == 0 {
			fmt.Println("no git includes")
		}
		for _, inc := range cfg.Includes {
			fmt.Printf("%s @ %s -> %s\n", inc.Source, inc.Ref, inc.Commit)
		}
		return
	}
	if len(o.adds) > 0 {
		check(runAdd(os.Stdout, cfg, o.adds, o.distro))
		return
	}
	// relative paths in the config are relative to the config file, not the working directory
	cfg.ResolvePaths(filepath.Dir(o.filename))

	selectedTasks, filtered := applySelection(cfg, o)

	switch {
	case o.lint:
		findings := cfg.Lint()
		if interactive && !o.plain && len(findings) > 0 {
			check(runTreeTUI(cfg.Title, "lint", lintTreeNodes(findings)))
		} else {
			printFindings(os.Stdout, findings)
		}
		if gorun.LintHasErrors(findings) {
			exit(1)
		}
		return
	case o.doctor:
		ok, err := runDoctor(ctx, cfg, o, interactive)
		check(err)
		if !ok {
			exit(1)
		}
		return
	}

	if showList(cfg, o, interactive, selectedTasks, filtered) {
		return
	}

	// check every server's task list up front, so config mistakes such as an unknown task
	// are reported before the TUI starts rather than lost inside it
	servers, err := cfg.ServersPipeline()
	inFile(err)
	// a server with no tasks of its kind has nothing to run, so it isn't listed or offered
	for name, server := range servers {
		if len(server.Tasks) == 0 {
			delete(servers, name)
		}
	}

	switch {
	case o.list:
		listAll(os.Stdout, cfg, o, interactive, servers, shownTasks(cfg, o, selectedTasks, filtered), filtered)
		return
	case o.listServers:
		list(cfg, o, interactive, "servers", serverTreeNodes(servers), func() { printServers(os.Stdout, servers) })
		return
	case o.dumpTasksDir != "":
		check(dumpTasks(cfg, o.dumpTasksDir, servers, selectedTasks))
		return
	}

	// Runs start with the server picker unless --run says to go straight ahead, so
	// nothing is deployed without an explicit choice.
	if !o.run {
		if !interactive {
			fatal(errors.New("the server picker needs an interactive terminal; pass --run (-r) to run without it"))
		}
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

	if useTUI {
		cfg.Origin.Trigger = "tui"
		if err := runTUI(ctx, cancel, cfg, o.verbose); err != nil {
			if errors.Is(err, gorun.ErrTasksFailed) {
				fmt.Fprintf(os.Stderr, "gorun: %v; see why with: gorun %s -why\n", err, o.filename)
			}
			exit(1)
		}
		return
	}

	// plain output: the plan, then a line per task as it finishes
	slog.Info("parsed config file")
	servers, err = cfg.ServersPipeline()
	inFile(err)
	for _, server := range servers {
		if len(server.Tasks) == 0 {
			continue
		}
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
	err = cfg.Run(ctx)
	stopAbortWatch()
	if err != nil {
		slog.Error("error executing tasks", slog.String("reason", err.Error()))
		if logPath != "" {
			err = fmt.Errorf("%w (logs: %s)", err, logPath)
		}
		if errors.Is(err, gorun.ErrTasksFailed) {
			err = fmt.Errorf("%w\nsee why with: gorun %s -why", err, o.filename)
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

// applySelection applies -parallel, -task or -bundles, and the server filters to cfg. It
// returns the tasks selected, if any, and whether the servers were filtered.
func applySelection(cfg *gorun.Config, o *options) (selectedTasks []string, filtered bool) {
	if o.parallel < 0 {
		fatal(errors.New("parallel must be 0 or greater"))
	}
	if o.parallelSet {
		cfg.MaxParallel = o.parallel
	}
	if o.force && o.checkOnly {
		fatal(errors.New("--force and --check cannot be used together"))
	}
	cfg.Force, cfg.CheckOnly = o.force, o.checkOnly

	var err error
	switch {
	case len(o.tasks) > 0 && len(o.bundles) > 0:
		fatal(errors.New("--task and --bundles cannot be used together"))
	case len(o.bundles) > 0:
		selectedTasks, err = selectBundles(cfg, o.bundles...)
		check(err)
	case len(o.tasks) > 0:
		// A named task is run on every selected server even when it is not part
		// of that server's configured pipeline, so one-off tasks work on any host.
		selectedTasks, err = cfg.ExpandTaskPatterns(o.tasks...)
		check(err)
		for i := range cfg.Servers {
			cfg.Servers[i].TaskNames = slices.Clone(selectedTasks)
		}
		cfg.SelectedTasks = selectedTasks
	}

	filter := gorun.ServerFilter{Names: o.servers, Exclude: o.exclude, Tags: o.tags, Groups: o.groups}
	cfg.Servers, err = cfg.SelectServers(filter)
	check(err)
	return selectedTasks, !filter.IsZero()
}

// list shows one of the -list-* trees: a collapsible tree in a terminal, or print's plain
// output with -plain, when not interactive, or when there is nothing to browse.
func list(cfg *gorun.Config, o *options, interactive bool, kind string, nodes []*treeNode, print func()) {
	if !interactive || o.plain || len(nodes) == 0 {
		print()
		return
	}
	check(runTreeTUI(cfg.Title, kind, nodes))
}

// showList handles -list-bundles, -list-tags, -list-groups and -list-tasks, and reports
// whether one of them was given.
func showList(cfg *gorun.Config, o *options, interactive bool, selectedTasks []string, filtered bool) bool {
	switch {
	case o.listBundles:
		list(cfg, o, interactive, "bundles", bundleTreeNodes(cfg), func() { printBundles(os.Stdout, cfg) })
	case o.listTags:
		list(cfg, o, interactive, "tags", tagTreeNodes(cfg, cfg.Servers, filtered), func() { printTags(os.Stdout, cfg, cfg.Servers, filtered) })
	case o.listGroups:
		list(cfg, o, interactive, "groups", groupTreeNodes(cfg, cfg.Servers, filtered), func() { printGroups(os.Stdout, cfg, cfg.Servers, filtered) })
	case o.listTasks:
		shown := shownTasks(cfg, o, selectedTasks, filtered)
		list(cfg, o, interactive, "tasks", taskTreeNodes(cfg, shown), func() { printTasks(os.Stdout, cfg, shown) })
	default:
		return false
	}
	return true
}

// shortUsage is -h: the flags for everyday use.
const shortUsage = `Usage: gorun [options] <Gorunfile>

Run the tasks in a Gorunfile on your servers. Without -r, a picker chooses the servers and
tasks first.

Start
  -init [Gorunfile]   write a new Gorunfile: asks for your servers, checks it can log in to
                      each one, and offers starting tasks
  -serve [Gorunfile]  the web UI, at http://localhost:8080

Run
  -r                  run without the picker (needed in scripts and CI)
  -check              a dry run: which tasks would run; changes nothing
  -server NAME        only this server; -tag TAG and -group GROUP pick servers too
  -task NAME          only this task, with what it depends on
                      (each repeatable, globs allowed: -server 'web-*')
  -v                  show every task and its output

Look
  -list               the servers, tasks, bundles, groups and tags
  -doctor             is the Gorunfile right, and is each server ready? changes nothing
  -why                why the newest failed run failed, and the likely fix
  -history            browse past runs

gorun -help-all shows every flag and environment variable.
`

// shownTasks is the tasks a selection would run, or nil to list every task.
func shownTasks(cfg *gorun.Config, o *options, selectedTasks []string, filtered bool) map[string]bool {
	if len(selectedTasks) == 0 && !filtered {
		return nil
	}
	shown := map[string]bool{}
	servers, err := cfg.ServersPipeline()
	if err != nil {
		fatal(fmt.Errorf("%s: %w", o.filename, err))
	}
	for _, server := range servers {
		for _, t := range server.Tasks {
			shown[t.Name] = true
		}
	}
	return shown
}

// listAll is -list: the servers, tasks, bundles, groups and tags, each a section of one tree,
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

// printUsage prints the help text to stderr.
func printUsage() { writeUsage(os.Stderr, false) }

// writeUsage writes the help text: the everyday flags, or with all every flag and environment
// variable.
func writeUsage(w io.Writer, all bool) {
	if !all {
		fmt.Fprint(w, shortUsage)
		return
	}
	fmt.Fprint(w, `Usage: gorun [options] <Gorunfile>

Run the tasks defined in a Gorunfile across one or more servers. By default gorun first
opens a picker to choose the servers (and tasks) to run; pass -run to skip it.

Options:
  -v        verbose: show every task and its output
  -plain    plain output instead of the TUI, and print the -list-* trees in full
            (default when stdout is not a terminal)
  -run, -r  run without the interactive server picker (needed when there is no terminal)
  -task     run only the named task on any selected server (repeatable; dependencies included);
            accepts globs ('deploy-*') and bundles ('@base')
  -bundles  run only the named bundle(s), replacing each server's task list (repeatable; globs allowed)
  -server   run only the named server (repeatable; accepts globs like 'web-*')
  -exclude-server  skip the named server (repeatable; accepts globs)
  -tag      run only servers with this tag (repeatable; servers need every tag)
  -group    run only servers in this server group (repeatable; servers need every group)
  -parallel N  run at most N hosts at once (0 = all servers)
  -force    run every task even when its check says there is nothing to do
  -check    only run the checks, as a dry run: say which tasks would run, change nothing
  -list     list the servers, tasks, bundles, groups and tags and exit (one collapsible tree in a terminal)
  -list-tasks  list available tasks and exit (a collapsible tree in a terminal)
  -list-servers  list servers and their task pipelines and exit (a collapsible tree in a terminal)
  -list-tags  list tags and the servers that have them and exit (a collapsible tree in a terminal)
  -list-groups  list server groups and the servers that have them and exit (a collapsible tree in a terminal)
  -list-bundles  list task bundles and what they expand to and exit (a collapsible tree in a terminal)
  -init [Gorunfile]  write a new Gorunfile: asks for servers, login and starting tasks in a terminal;
            -title, -hosts 'web1=10.0.0.5,10.0.0.6:2222', -user, -key and -add give the answers
  -lint     check the Gorunfile for mistakes and risks (tasks nothing uses, missing sudo, secrets in the
            file, always-running tasks, unreadable files) and exit 1 when there is an error
  -doctor   lint the Gorunfile (errors and warnings), then check each selected server over SSH: it
            connects, who it logs in as, its distribution, passwordless sudo, free disk and clock;
            changes nothing, exit 1 on a lint error or a failing server
  -library  list the built-in task catalog (Docker, fail2ban, firewall, chrony, ...); with -distro only its entries
  -add NAME[:param=value,...]  save a catalog entry's tasks into the Gorunfile (repeatable)
  -distro D  the distribution -init, -add and -library write tasks for: ubuntu, debian, rhel, rocky,
            alma, fedora, alpine or arch (default: the Gorunfile's server tags, else ubuntu)
  -dump     print a starting Gorunfile that works as-is and documents every option
  -dump-tasks DIR  dump each task as a file in DIR and exit
  -update-includes  look up every git include's ref again, update the lock file and exit
  -version  print version and exit
  -help-all  print this help; -h prints only the everyday flags
  -pull-model  download the web UI assistant's llama.cpp and model now (into GORUN_LLM_DIR), not on the first question
  -serve [Gorunfile]  start the web service (scheduler, NATS, web UI); -web is an alias
                      without a Gorunfile, it keeps one in the history database
  -live  with -serve: only the Live, History and Assistant pages, for runs started elsewhere;
         no Gorunfile, given or kept in the database
  -history  view historical runs
  -why      explain the newest failed run (of the Gorunfile, when one is given): what failed where,
            the end of what it printed, a likely fix, what it held up, and how to run it again

Environment variables (can be overridden via the process environment or a .env file
in the current working directory; .env values never override variables already set
in the environment):

  GORUN_NAME                          default: gorun
  GORUN_ADDRESS                       default: :8080 (-serve listen address)
  GORUN_ADMIN_PASSWORD                default: unset (-serve: a password that signs in as admin; or add users on the Users page)
  GORUN_PROXY_USERS                   default: unset (-serve: proxy users who are plain users, or * for anyone the proxy names)
  GORUN_ASSISTANT_CAPTURE             default: unset (-serve: keep assistant answers in the history database for training)
  GORUN_ADMINS                        default: unset (-serve: proxy users, by X-Forwarded-User, who are admins)
  GORUN_DB_PATH                       default: ~/.gorun/gorun.db; or a postgres:// or mysql:// URL
  GORUN_CACHE_DIR                     default: ~/.cache/gorun (git includes are kept here)
  GORUN_LOG_FILE                      default: ~/.gorun/gorun.log (appended to on every run)
  GORUN_EVENT_TOPIC                   default: gorun.events
  GORUN_SKIP_NATS                     default: unset (set to skip NATS publishing)
  GORUN_LABELS                        default: unset (labels for every run: ticket=CHG-42,team=ops)
  GORUN_NATS_CLIENT_URL               default: nats://127.0.0.1:4222
  GORUN_NATS_CLIENT_NAME              default: GORUN_NAME (or gorun)
  GORUN_NATS_CLIENT_ALLOW_RECONNECT   default: true
  GORUN_NATS_CLIENT_RECONNECT_WAIT    default: nats default (e.g. 2s)
  GORUN_NATS_CLIENT_TIMEOUT           default: nats default (e.g. 5s)
  GORUN_NATS_SERVER_CONFIG            default: none (NATS server config for the server -serve starts)
  GORUN_LLM_DIR                       default: $GORUN_CACHE_DIR/llm (where the assistant's llama.cpp and model are kept)
  GORUN_LLM_URL                       default: unset (an OpenAI-compatible API for the web UI's assistant, instead of the built-in model; https://api.anthropic.com for Claude)
  GORUN_LLM_MODEL                     default: gorun's Qwen3 4B (a GGUF path or https URL; a model name with GORUN_LLM_URL)
  GORUN_LLM_API_KEY                   default: unset (sent as a bearer token)

OpenTelemetry SDK variables (OTEL_*) are also honoured by the instrumented build.
Exporters are disabled unless an OTLP endpoint or exporter is configured.
`)
}

package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/typo"
)

// command is one of gorun's subcommands. The picker, a bare gorun, has the name "".
type command struct {
	name    string
	args    string // how its arguments are written in its help, e.g. "[TASK|BUNDLE...]"
	summary string // one line, for gorun help
	about   string // a paragraph, for gorun help NAME
	options string // its options, as gorun help NAME shows them
	hidden  bool   // left out of the short help and completion
	// minArgs and maxArgs bound its positional arguments; maxArgs -1 means any number.
	minArgs, maxArgs int
	file             fileNeed
	flags            func(fs *flag.FlagSet, o *options)
}

// fileNeed is whether a command reads a Gorunfile.
type fileNeed int

const (
	noFile       fileNeed = iota // never reads one
	optionalFile                 // uses the one found, and works without
	needFile                     // fails without one
)

// Option help shared by several commands.
const (
	fileOption = `  -f, --file PATH      the Gorunfile (default: ./Gorunfile, or the nearest one in a parent folder)
`
	serverOptions = `  -s, --server NAME    only this server
  -g, --group GROUP    only servers in this group (servers need every group given)
  -t, --tag TAG        only servers with this tag (servers need every tag given)
  -x, --exclude NAME   skip this server
                       (each repeatable; globs allowed: -s 'web-*')
`
	runOptions = `  -v                   show every task and its output
  --plain              plain lines instead of the live view (the default when not in a terminal)
  --parallel N         run at most N servers at once (0 = all)
`
)

// commands are gorun's subcommands, in the order the help lists them.
var commands = []command{
	{
		name: "", args: "", summary: "pick servers and tasks, then run",
		about:   "Opens the picker: choose the servers and tasks, then watch them run. Without a Gorunfile, it offers to write one.",
		options: fileOption + serverOptions + runOptions + "  --force              run every task even when its check says there is nothing to do\n",
		file:    optionalFile, flags: func(fs *flag.FlagSet, o *options) {
			serverFlags(fs, o)
			runFlags(fs, o)
			fs.BoolVar(&o.force, "force", false, "")
		},
	},
	{
		name: "init", args: "[FILE]", summary: "write a new Gorunfile: asks for your servers and checks each one",
		about: "Writes a new Gorunfile (default: ./Gorunfile). In a terminal it asks for your servers, the SSH login and starting tasks, checks it can log in to each server, and offers a dry run. The options give the answers instead, for scripts. It never overwrites a file.",
		options: `  --title TEXT         the Gorunfile's title
  --hosts LIST         the servers: 'web1=10.0.0.5,10.0.0.6:2222'
  --user NAME          the SSH user
  --key PATH           the SSH private key
  --add NAME[:k=v,..]  a library entry to start with (repeatable; gorun add lists them)
  --distro D           write tasks for one distribution: ubuntu, debian, rhel, rocky, alma, fedora,
                       alpine or arch (default: every distribution)
  --example            print a Gorunfile that runs as-is and documents every option, and write nothing
`,
		maxArgs: 1, file: noFile,
		flags: func(fs *flag.FlagSet, o *options) {
			fs.StringVar(&o.title, "title", "", "")
			fs.StringVar(&o.hosts, "hosts", "", "")
			fs.StringVar(&o.user, "user", "", "")
			fs.StringVar(&o.key, "key", "", "")
			fs.Var(&o.adds, "add", "")
			fs.StringVar(&o.distro, "distro", "", "")
			fs.BoolVar(&o.example, "example", false, "")
		},
	},
	{
		name: "run", args: "[TASK|BUNDLE...]", summary: "run now, without the picker (scripts and CI)",
		about:   "Runs the named tasks and bundles, with what they depend on, on the chosen servers; with no names, each server's own tasks. Shows the live view in a terminal and plain lines otherwise. Exits 1 when a task fails.",
		options: fileOption + serverOptions + runOptions + "  --force              run every task even when its check says there is nothing to do\n",
		maxArgs: -1, file: needFile,
		flags: func(fs *flag.FlagSet, o *options) {
			serverFlags(fs, o)
			runFlags(fs, o)
			fs.BoolVar(&o.force, "force", false, "")
		},
	},
	{
		name: "check", args: "[TASK|BUNDLE...]", summary: "a dry run: which tasks would run; changes nothing",
		about:   "Runs only each task's check, so it says which tasks would run and changes nothing. Takes the same names and options as gorun run.",
		options: fileOption + serverOptions + runOptions,
		maxArgs: -1, file: needFile,
		flags: func(fs *flag.FlagSet, o *options) { serverFlags(fs, o); runFlags(fs, o) },
	},
	{
		name: "list", args: "[servers|tasks|bundles|groups|tags]", summary: "the servers, tasks, bundles, groups and tags",
		about:   "Lists what the Gorunfile has: everything, or one kind. A collapsible tree in a terminal, plain text otherwise.",
		options: fileOption + serverOptions + "  --plain              plain text instead of the tree\n",
		maxArgs: 1, file: needFile,
		flags: func(fs *flag.FlagSet, o *options) { serverFlags(fs, o); fs.BoolVar(&o.plain, "plain", false, "") },
	},
	{
		name: "doctor", summary: "is the Gorunfile right, and is each server ready? changes nothing",
		about: "Checks the Gorunfile for mistakes and risks (tasks nothing uses, missing sudo, secrets in the file, tasks with no check or verify, unreadable files), then each chosen server over SSH: it connects, who it logs in as, its distribution, passwordless sudo, free disk and the clock. Changes nothing. Exits 1 on a Gorunfile error or a failing server.",
		options: fileOption + serverOptions + `  --no-ssh             check only the Gorunfile, and list suggestions too
  --plain              plain text instead of the tree
`,
		file: needFile,
		flags: func(fs *flag.FlagSet, o *options) {
			serverFlags(fs, o)
			fs.BoolVar(&o.noSSH, "no-ssh", false, "")
			fs.BoolVar(&o.plain, "plain", false, "")
		},
	},
	{
		name: "why", summary: "why the newest failed run failed, and the likely fix",
		about:   "Explains the newest failed run of the Gorunfile (of any Gorunfile when there is none here): what failed where, the end of what it printed, a likely fix, what it held up, and how to run it again.",
		options: fileOption, file: optionalFile,
	},
	{
		name: "history", summary: "browse past runs",
		about: "Browse past runs, their tasks and output.", file: noFile,
	},
	{
		name: "web", summary: "the web UI, at http://localhost:8080",
		about:   "Starts the web service: the web UI, the scheduler and NATS. It serves the Gorunfile found here, writing edits back to it; with none, it keeps Gorunfiles in the history database.",
		options: fileOption + "  --live               only the Live, Stats, History and Assistant pages, for runs started elsewhere\n",
		file:    optionalFile,
		flags:   func(fs *flag.FlagSet, o *options) { fs.BoolVar(&o.live, "live", false, "") },
	},
	{
		name: "add", args: "[NAME[:VALUE]...]", summary: "write a task for you to change: install a package, add a user, copy a file, ...",
		about: "Writes an ordinary task into your Gorunfile, with its check, command and verify, for you to read and change; gorun doesn't touch it afterwards.\n\n  gorun add                          what it can write\n  gorun add package:nginx            install a package\n  gorun add service:nginx            install it, and keep its service running\n  gorun add user:deploy              add a user\n  gorun add folder:/srv/app          make a folder\n  gorun add file:src=app.conf,dst=/etc/app/app.conf\n\nThe library has bigger ones too, such as docker and fail2ban. A task is written for every distribution, and each server runs its own part.",
		options: fileOption + `  --distro D           only this distribution: ubuntu, debian, rhel, rocky, alma, fedora, alpine or arch
  --plain              plain text instead of the tree
`,
		maxArgs: -1, file: optionalFile,
		flags: func(fs *flag.FlagSet, o *options) {
			fs.StringVar(&o.distro, "distro", "", "")
			fs.BoolVar(&o.plain, "plain", false, "")
		},
	},
	{
		name: "secret", args: "[set NAME|list|rm NAME|reset]", summary: "save passwords, tokens and keys, encrypted, for tasks to use",
		about: "Saves secrets, encrypted, in the history database, where the web UI's Secrets page shows their names too. A task reads one by name, envvars = { DB_PASSWORD = \"$DB_PASSWORD\" }, and runs hide its value from their output, the history and webhooks. No command shows a saved value.\n\n" +
			"  gorun secret set NAME         asks for the value, without showing it\n  gorun secret set NAME < FILE  reads it from a file, such as a private key\n  gorun secret list             the names, and when each was saved\n  gorun secret rm NAME          deletes one\n  gorun secret reset            when the key file is lost: deletes what can't be read, after asking",
		maxArgs: -1, file: noFile,
	},
	{name: "version", summary: "print the version", about: "Prints gorun's version.", file: noFile},
	{
		name: "completion", args: "bash|zsh|fish", summary: "shell completion",
		about:   "Prints a completion script. Add one line to your shell's startup file:\n\n  bash: source <(gorun completion bash)\n  zsh:  source <(gorun completion zsh)\n  fish: gorun completion fish | source",
		minArgs: 1, maxArgs: 1, file: noFile,
	},
	{
		name: "help", args: "[COMMAND]", summary: "help for gorun or one command",
		about:   "Shows the commands, or one command's options.",
		options: "  --all                every command, hidden ones too, and the environment variables\n",
		maxArgs: 1, file: noFile,
		flags: func(fs *flag.FlagSet, o *options) { fs.BoolVar(&o.all, "all", false, "") },
	},
	{
		name: "update-includes", summary: "look up every git include's ref again and update the lock file",
		about:   "Looks up the ref of every git include again, updates the lock file, and prints what each points at.",
		options: fileOption, hidden: true, file: needFile,
	},
	{
		name: "dump-tasks", args: "DIR [TASK|BUNDLE...]", summary: "write each task's script into DIR",
		about:   "Writes each task's script into DIR, as each chosen server would run it.",
		options: fileOption + serverOptions,
		hidden:  true, minArgs: 1, maxArgs: -1, file: needFile,
		flags: serverFlags,
	},
	{
		name: "pull-model", summary: "download the assistant's llama.cpp and model now",
		about:  "Downloads the web UI assistant's llama.cpp and model into GORUN_LLM_DIR now, not on the first question.",
		hidden: true, file: noFile,
	},
	{
		name: "__complete", args: "KIND", summary: "names for shell completion",
		about:   "Prints names for the completion scripts: commands, tasks, servers, tags, groups, kinds or library.",
		options: fileOption, hidden: true, minArgs: 1, maxArgs: 1, file: optionalFile,
	},
}

// removedFlags point each flag that gorun no longer has to what replaced it.
var removedFlags = map[string]string{
	"r": `gorun run`, "run": `gorun run`, "serve": `gorun web`, "web": `gorun web`, "live": `gorun web --live`,
	"init": `gorun init`, "list": `gorun list`, "list-tasks": `gorun list tasks`, "list-servers": `gorun list servers`,
	"list-bundles": `gorun list bundles`, "list-groups": `gorun list groups`, "list-server-groups": `gorun list groups`,
	"list-tags": `gorun list tags`, "lint": `gorun doctor --no-ssh`, "doctor": `gorun doctor`, "why": `gorun why`,
	"history": `gorun history`, "dump": `gorun init --example`, "dump-tasks": `gorun dump-tasks DIR`,
	"library": `gorun add`, "add": `gorun add NAME`, "check": `gorun check`, "task": `gorun run TASK`,
	"bundles": `gorun run BUNDLE`, "exclude-server": `-x NAME`, "update-includes": `gorun update-includes`,
	"pull-model": `gorun pull-model`, "help-all": `gorun help --all`, "complete": `gorun completion`,
}

// usageError is a mistake on the command line; gorun exits 2 for it.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usageErrorf(format string, args ...any) error { return usageError{fmt.Sprintf(format, args...)} }

// lookupCommand finds a command by name.
func lookupCommand(name string) (command, bool) {
	for _, c := range commands {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

// serverFlags defines the options that choose servers.
func serverFlags(fs *flag.FlagSet, o *options) {
	for _, names := range [][2]string{{"s", "server"}, {"g", "group"}, {"t", "tag"}, {"x", "exclude"}} {
		dst := map[string]*stringSlice{"server": &o.servers, "group": &o.groups, "tag": &o.tags, "exclude": &o.exclude}[names[1]]
		fs.Var(dst, names[0], "")
		fs.Var(dst, names[1], "")
	}
}

// runFlags defines the options of commands that run tasks.
func runFlags(fs *flag.FlagSet, o *options) {
	fs.BoolVar(&o.verbose, "v", false, "")
	fs.BoolVar(&o.plain, "plain", false, "")
	fs.IntVar(&o.parallel, "parallel", 0, "")
}

// parseCommandLine reads gorun's arguments: a command, then its options and arguments in any
// order.
func parseCommandLine(args []string) (*options, error) {
	o := &options{}
	if len(args) > 0 {
		switch args[0] {
		case "-h", "-help", "--help":
			o.command = "help"
			return o, nil
		case "-version", "--version":
			o.command = "version"
			return o, nil
		}
	}
	name := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	c, ok := lookupCommand(name)
	if !ok {
		return nil, unknownCommand(name)
	}
	o.command = name

	fs := flag.NewFlagSet("gorun "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if c.file != noFile {
		fs.StringVar(&o.filename, "f", "", "")
		fs.StringVar(&o.filename, "file", "", "")
	}
	if c.flags != nil {
		c.flags(fs, o)
	}
	names, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		o.command, o.names = "help", []string{name}
		if name == "" {
			o.names = nil
		}
		return o, nil
	}
	if err != nil {
		return nil, flagError(c, err)
	}
	fs.Visit(func(f *flag.Flag) { o.parallelSet = o.parallelSet || f.Name == "parallel" })
	o.names = names

	switch {
	case len(names) < c.minArgs:
		return nil, usageErrorf("gorun %s needs %s; see gorun help %s", name, c.args, name)
	case c.maxArgs >= 0 && len(names) > c.maxArgs:
		if c.maxArgs == 0 {
			return nil, usageErrorf("gorun %s takes no arguments, but got %q; see gorun help %s", strings.TrimSpace(name), names[0], name)
		}
		return nil, usageErrorf("gorun %s takes %s, but got %q; see gorun help %s", name, c.args, names, name)
	}
	return o, nil
}

// parseInterspersed parses fs from args, letting options come after the arguments as well as
// before, and returns the arguments.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var names []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return names, nil
		}
		// after "--", everything is an argument
		if consumed := len(args) - len(rest); consumed > 0 && args[consumed-1] == "--" {
			return append(names, rest...), nil
		}
		names = append(names, rest[0])
		args = rest[1:]
	}
}

// flagError explains a bad option, pointing a removed flag to what replaced it.
func flagError(c command, err error) error {
	where := strings.TrimSpace("gorun " + c.name)
	msg := err.Error()
	if name, ok := strings.CutPrefix(msg, "flag provided but not defined: -"); ok {
		if now, ok := removedFlags[name]; ok {
			return usageErrorf("-%s is gone: use %s (see gorun help)", name, now)
		}
		return usageErrorf("%s has no option -%s; see gorun help %s", where, name, c.name)
	}
	return usageErrorf("%s: %s; see gorun help %s", where, msg, c.name)
}

// unknownCommand explains a first argument that is no command: a typo of one, a task or bundle
// meant for gorun run, or a Gorunfile meant for -f.
func unknownCommand(name string) error {
	if _, err := os.Stat(name); err == nil && !strings.Contains(name, "*") {
		if isGorunfile(name) {
			return usageErrorf("%q is a file, not a command: gorun finds ./Gorunfile by itself, and -f names another (gorun -f %s, gorun run -f %s)", name, name, name)
		}
	}
	if path, ok := findGorunfile(); ok {
		cfg := gorun.Config{}
		if cfg.LoadFile(path) == nil {
			_, task := cfg.Tasks[name]
			_, bundle := cfg.Bundles[name]
			if task || bundle {
				return usageErrorf("no command %q; to run it: gorun run %s", name, name)
			}
		}
	}
	if s := suggest(name, visibleCommandNames()); len(s) > 0 {
		return usageErrorf("no command %q; did you mean %s? (gorun help lists them)", name, joinOr(s))
	}
	return usageErrorf("no command %q; gorun help lists them", name)
}

// isGorunfile reports whether path loads as a Gorunfile.
func isGorunfile(path string) bool {
	cfg := gorun.Config{}
	return cfg.LoadFile(path) == nil
}

// visibleCommandNames are the commands the help and completion offer.
func visibleCommandNames() []string {
	var names []string
	for _, c := range commands {
		if c.name != "" && !c.hidden && !strings.HasPrefix(c.name, "_") {
			names = append(names, c.name)
		}
	}
	return names
}

// findGorunfile looks for a Gorunfile in the working folder and then each parent, the way make
// finds a Makefile. It returns the path relative to the working folder.
func findGorunfile() (string, bool) {
	wd, err := os.Getwd()
	if err != nil {
		return "", false
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		path := filepath.Join(dir, "Gorunfile")
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			if rel, err := filepath.Rel(wd, path); err == nil {
				return rel, true
			}
			return path, true
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
	}
}

// resolveNames sorts the names given to gorun run into tasks and bundles. A name may be a task,
// a bundle, a glob of either, or "@bundle". An unknown name fails with the closest names, and
// never runs a guess.
func resolveNames(cfg *gorun.Config, names []string) (tasks, bundles []string, err error) {
	taskNames := slices.Sorted(maps.Keys(cfg.Tasks))
	bundleNames := slices.Sorted(maps.Keys(cfg.Bundles))
	for _, name := range names {
		if b, ok := strings.CutPrefix(name, gorun.BundlePrefix); ok {
			bundles = append(bundles, b)
			continue
		}
		if strings.ContainsAny(name, "*?[") {
			switch {
			case anyMatch(name, taskNames):
				tasks = append(tasks, name)
			case anyMatch(name, bundleNames):
				bundles = append(bundles, name)
			default:
				return nil, nil, usageErrorf("no task or bundle matches %q; gorun list tasks shows them", name)
			}
			continue
		}
		_, isTask := cfg.Tasks[name]
		_, isBundle := cfg.Bundles[name]
		switch {
		case isTask:
			tasks = append(tasks, name)
		case isBundle:
			bundles = append(bundles, name)
		default:
			msg := fmt.Sprintf("no task or bundle %q", name)
			if s := suggest(name, append(taskNames, bundleNames...)); len(s) > 0 {
				msg += fmt.Sprintf("; did you mean %s?", joinOr(s))
			} else {
				msg += "; gorun list tasks shows them"
			}
			return nil, nil, usageError{msg}
		}
	}
	return tasks, bundles, nil
}

// anyMatch reports whether the glob matches any of names.
func anyMatch(glob string, names []string) bool {
	for _, n := range names {
		if ok, _ := filepath.Match(glob, n); ok {
			return true
		}
	}
	return false
}

// suggest returns up to three of candidates that name is likely a typo of, closest first.
func suggest(name string, candidates []string) []string {
	type scored struct {
		name string
		d    int
	}
	lower := strings.ToLower(name)
	limit := max(2, len(name)/3)
	var found []scored
	for _, c := range candidates {
		lc := strings.ToLower(c)
		d := typo.Distance(lower, lc)
		switch {
		case d <= limit:
		case len(lower) >= 3 && (strings.HasPrefix(lc, lower) || strings.Contains(lc, lower)):
			d = limit + 1 // a part of the name: after the near misses
		default:
			continue
		}
		found = append(found, scored{c, d})
	}
	slices.SortFunc(found, func(a, b scored) int {
		return cmp.Or(cmp.Compare(a.d, b.d), strings.Compare(a.name, b.name))
	})
	var out []string
	for _, f := range found[:min(3, len(found))] {
		out = append(out, f.name)
	}
	return out
}

// shortUsage is gorun help: the commands for everyday use.
const shortUsage = `Usage: gorun [command] [options]

Run the tasks in a Gorunfile on your servers. gorun uses ./Gorunfile, or the nearest one in a
parent folder; -f names another.

  gorun                    pick servers and tasks, then run
  gorun init [FILE]        write a new Gorunfile: asks for your servers and checks each one
  gorun run [TASK...]      run now, without the picker (scripts and CI)
  gorun check [TASK...]    a dry run: which tasks would run; changes nothing
  gorun list [KIND]        the servers, tasks, bundles, groups and tags
  gorun doctor             is the Gorunfile right, and is each server ready? changes nothing
  gorun why                why the newest failed run failed, and the likely fix
  gorun history            browse past runs
  gorun web                the web UI, at http://localhost:8080
  gorun add [NAME...]      the task library; with names, save them into the Gorunfile
  gorun secret set NAME    save a password, token or key, encrypted, for tasks to use
  gorun version, gorun completion bash|zsh|fish

Choose servers with -s NAME, -g GROUP, -t TAG and -x NAME to skip one (each repeatable,
globs allowed: -s 'web-*'). -v shows every task and its output.

gorun help COMMAND shows a command's options; gorun help --all shows everything.
`

// writeUsage writes the help: the everyday commands, or with all every command, its options,
// and the environment variables.
func writeUsage(w io.Writer, all bool) {
	fmt.Fprint(w, shortUsage)
	if !all {
		return
	}
	for _, c := range commands {
		fmt.Fprintln(w, "\n"+strings.Repeat("-", 72))
		writeCommandHelp(w, c)
	}
	fmt.Fprintln(w, "\n"+strings.Repeat("-", 72))
	fmt.Fprint(w, envHelp)
}

// writeCommandHelp writes gorun help NAME.
func writeCommandHelp(w io.Writer, c command) {
	usage := strings.TrimSpace(strings.Join([]string{"gorun", c.name, c.args}, " "))
	usage = strings.Join(strings.Fields(usage), " ")
	if c.options != "" {
		usage += " [options]"
	}
	fmt.Fprintf(w, "Usage: %s\n\n%s\n", usage, wrap(c.about, 96))
	if c.options != "" {
		fmt.Fprintf(w, "\nOptions:\n%s", c.options)
	}
}

// wrap breaks text into lines of at most width, keeping its own line breaks.
func wrap(text string, width int) string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		if strings.HasPrefix(para, " ") || para == "" {
			out = append(out, para)
			continue
		}
		line := ""
		for _, word := range strings.Fields(para) {
			if line != "" && len(line)+1+len(word) > width {
				out = append(out, line)
				line = ""
			}
			if line != "" {
				line += " "
			}
			line += word
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// envHelp is the environment variables, for gorun help --all.
const envHelp = `Environment variables (from the environment, or a .env file in the working folder; .env
never overrides a variable already set):

  GORUN_NAME                          default: gorun
  GORUN_ADDRESS                       default: :8080 (gorun web's listen address)
  GORUN_ADMIN_PASSWORD                default: unset (gorun web: a password that signs in as admin; with no admin yet, gorun web generates one and prints it)
  GORUN_PROXY_USERS                   default: unset (gorun web: proxy users who are plain users, or * for anyone the proxy names)
  GORUN_ASSISTANT_CAPTURE             default: unset (gorun web: keep assistant answers in the history database for training)
  GORUN_ADMINS                        default: unset (gorun web: proxy users, by X-Forwarded-User, who are admins)
  GORUN_DB_PATH                       default: ~/.gorun/gorun.db; or a postgres:// or mysql:// URL
  GORUN_SECRET_KEY_FILE               default: gorun-secret.key beside the database (the key the saved secrets are encrypted with; back it up)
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
  GORUN_NATS_SERVER_CONFIG            default: none (NATS server config for the server gorun web starts)
  GORUN_LLM_CPU                       default: unset (1 keeps the built-in model on the CPU, never a GPU)
  GORUN_LLM_CONTEXT                   default: 16384 (tokens the built-in model holds: the chat, its context and the reply; each takes about 150 KB of memory)
  GORUN_LLM_DIR                       default: $GORUN_CACHE_DIR/llm (where the assistant's llama.cpp and model are kept)
  GORUN_LLM_URL                       default: unset (an OpenAI-compatible API for the web UI's assistant, instead of the built-in model; https://api.anthropic.com for Claude)
  GORUN_LLM_MODEL                     default: gorun's Qwen3 4B (a GGUF path or https URL; a model name with GORUN_LLM_URL)
  GORUN_LLM_API_KEY                   default: unset (sent as a bearer token)

OpenTelemetry SDK variables (OTEL_*) are also honoured by the instrumented build.
Exporters are disabled unless an OTLP endpoint or exporter is configured.
`

// joinOr lists names as "a", "a or b", or "a, b or c".
func joinOr(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

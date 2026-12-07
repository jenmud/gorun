package main

import (
	"bufio"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jenmud/gorun"
)

func TestParseCommandLine(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		command string
		names   []string
		check   func(o *options) bool
	}{
		{nil, "", nil, nil},
		{[]string{"-v"}, "", nil, func(o *options) bool { return o.verbose }},
		{[]string{"run"}, "run", nil, nil},
		{[]string{"run", "deploy", "-s", "web-*", "restart", "--group", "db", "-v"}, "run", []string{"deploy", "restart"},
			func(o *options) bool {
				return o.verbose && slices.Equal(o.servers, []string{"web-*"}) && slices.Equal(o.groups, []string{"db"})
			}},
		{[]string{"run", "-f", "x/Gorunfile", "--parallel", "0"}, "run", nil, func(o *options) bool { return o.filename == "x/Gorunfile" && o.parallelSet }},
		{[]string{"run", "--", "-odd"}, "run", []string{"-odd"}, nil},
		{[]string{"check", "-x", "a", "-t", "prod"}, "check", nil, func(o *options) bool { return o.exclude[0] == "a" && o.tags[0] == "prod" }},
		{[]string{"list", "tasks"}, "list", []string{"tasks"}, nil},
		{[]string{"doctor", "--no-ssh"}, "doctor", nil, func(o *options) bool { return o.noSSH }},
		{[]string{"web", "--live"}, "web", nil, func(o *options) bool { return o.live }},
		{[]string{"init", "prod/Gorunfile", "--hosts", "a=1.2.3.4", "--add", "docker"}, "init", []string{"prod/Gorunfile"},
			func(o *options) bool { return o.hosts == "a=1.2.3.4" && o.adds[0] == "docker" }},
		{[]string{"init", "--example"}, "init", nil, func(o *options) bool { return o.example }},
		{[]string{"add", "docker", "--distro", "rocky"}, "add", []string{"docker"}, func(o *options) bool { return o.distro == "rocky" }},
		{[]string{"help", "run"}, "help", []string{"run"}, nil},
		{[]string{"run", "-h"}, "help", []string{"run"}, nil},
		{[]string{"--help"}, "help", nil, nil},
		{[]string{"-h"}, "help", nil, nil},
		{[]string{"--version"}, "version", nil, nil},
		{[]string{"completion", "bash"}, "completion", []string{"bash"}, nil},
	} {
		o, err := parseCommandLine(tc.args)
		if err != nil {
			t.Errorf("%q: %v", tc.args, err)
			continue
		}
		if o.command != tc.command || !slices.Equal(o.names, tc.names) || tc.check != nil && !tc.check(o) {
			t.Errorf("%q = command %q, names %q, %+v", tc.args, o.command, o.names, o)
		}
	}
}

// Mistakes on the command line are usage errors, which exit 2, and say what to do instead.
func TestParseCommandLineMistakes(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-serve"}, `-serve is gone: use gorun web`},
		{[]string{"-r"}, `-r is gone: use gorun run`},
		{[]string{"run", "-task", "x"}, `-task is gone: use gorun run TASK`},
		{[]string{"doctor", "-lint"}, `-lint is gone: use gorun doctor --no-ssh`},
		{[]string{"-dump"}, `-dump is gone: use gorun init --example`},
		{[]string{"lsit"}, `no command "lsit"; did you mean list`},
		{[]string{"histroy"}, `did you mean history?`},
		{[]string{"run", "-q"}, `gorun run has no option -q`},
		{[]string{"why", "extra"}, `gorun why takes no arguments`},
		{[]string{"completion"}, `gorun completion needs bash|zsh|fish`},
		{[]string{"list", "a", "b"}, `gorun list takes`},
		{[]string{"history", "-f", "x"}, `gorun history has no option -f`},
	} {
		_, err := parseCommandLine(tc.args)
		var ue usageError
		if !errors.As(err, &ue) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want a usage error with %q", tc.args, err, tc.want)
		}
	}
}

// A task or bundle given as the command points to gorun run, and a Gorunfile to -f.
func TestUnknownCommandHints(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeFile(t, "Gorunfile", "[tasks.deploy]\ncmd = \"true\"\nlocal = true\n\n[bundles.base]\ntasks = [\"deploy\"]\n\n[servers.hosts.a]\n")
	for args, want := range map[string]string{
		"deploy":    "to run it: gorun run deploy",
		"base":      "to run it: gorun run base",
		"Gorunfile": "is a file, not a command",
	} {
		if _, err := parseCommandLine([]string{args}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", args, err, want)
		}
	}
}

func TestFindGorunfile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Gorunfile"), "")
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	if got, ok := findGorunfile(); !ok || got != filepath.Join("..", "..", "Gorunfile") {
		t.Errorf("findGorunfile() = %q, %v; want ../../Gorunfile", got, ok)
	}
	t.Chdir(t.TempDir())
	if got, ok := findGorunfile(); ok {
		t.Errorf("findGorunfile() found %q in an empty folder", got)
	}
}

func TestResolveNames(t *testing.T) {
	cfg := &gorun.Config{
		Tasks:   map[string]gorun.Task{"deploy": {}, "deploy-db": {}, "restart": {}},
		Bundles: map[string]gorun.Bundle{"base": {}, "web-all": {}},
	}
	tasks, bundles, err := resolveNames(cfg, []string{"deploy", "base", "dep*", "web-*", "@base"})
	if err != nil || !slices.Equal(tasks, []string{"deploy", "dep*"}) || !slices.Equal(bundles, []string{"base", "web-*", "base"}) {
		t.Errorf("resolveNames = %q, %q, %v", tasks, bundles, err)
	}
	for name, want := range map[string]string{
		"deploi": `no task or bundle "deploi"; did you mean deploy?`,
		"bsae":   `did you mean base?`,
		"zz*":    `no task or bundle matches "zz*"`,
		"xyzzy":  `gorun list tasks shows them`,
	} {
		_, _, err := resolveNames(cfg, []string{name})
		var ue usageError
		if !errors.As(err, &ue) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", name, err, want)
		}
	}
}

func TestSuggest(t *testing.T) {
	names := []string{"deploy", "deploy-db", "restart", "nginx-reload"}
	for name, want := range map[string][]string{
		"deploi":  {"deploy"},
		"deploy-": {"deploy", "deploy-db"},
		"retsart": {"restart"},
		"nginx":   {"nginx-reload"},
		"zzzz":    nil,
	} {
		if got := suggest(name, names); !slices.Equal(got, want) {
			t.Errorf("suggest(%q) = %q, want %q", name, got, want)
		}
	}
}

// The short help names every visible command; each command's help names every option it has.
func TestHelpCoversEveryCommandAndOption(t *testing.T) {
	var short strings.Builder
	writeUsage(&short, false)
	for _, name := range visibleCommandNames() {
		if !strings.Contains(short.String(), "gorun "+name) {
			t.Errorf("the short help lacks gorun %s", name)
		}
	}
	for _, c := range commands {
		var help strings.Builder
		writeCommandHelp(&help, c)
		fs := flag.NewFlagSet(c.name, flag.ContinueOnError)
		var o options
		if c.file != noFile {
			fs.String("f", "", "")
			fs.String("file", "", "")
		}
		if c.flags != nil {
			c.flags(fs, &o)
		}
		fs.VisitAll(func(f *flag.Flag) {
			want := "--" + f.Name
			if len(f.Name) == 1 {
				want = "-" + f.Name
			}
			if !strings.Contains(help.String(), want) {
				t.Errorf("gorun help %s doesn't mention %s", c.name, want)
			}
		})
	}
}

func TestCompletionScripts(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		script, err := completionScript(shell)
		if err != nil || !strings.Contains(script, "__complete") {
			t.Errorf("completion %s: %v", shell, err)
		}
	}
	if _, err := completionScript("tcsh"); err == nil {
		t.Error("completion tcsh should fail")
	}
	names, _ := completionNames("commands", "")
	if !slices.Contains(names, "run") || slices.Contains(names, "__complete") || slices.Contains(names, "pull-model") {
		t.Errorf("completion commands = %q", names)
	}
}

// gorunLine matches a gorun command line: the program, then the rest of the line.
var gorunLine = regexp.MustCompile(`(?:^|[\s\x60(>"])(?:gorun|go run \./cmd)[ \t]+([^\n]*)`)

// removedFlag matches a flag gorun no longer has.
var removedFlag = regexp.MustCompile(`(?:^|\s)-{1,2}(serve|web|r|run|init|lint|doctor|why|history|list|list-[a-z-]+|dump|dump-tasks|library|add|task|bundles|check|update-includes|help-all|live|server|exclude-server|complete)\b`)

// oldUse says what is wrong with a gorun command line written the way gorun ran before it had
// commands, or "" when it is fine.
func oldUse(rest string) string {
	first, _, _ := strings.Cut(rest, " ")
	if _, ok := lookupCommand(first); ok {
		return ""
	}
	if strings.Contains(first, "Gorunfile") && !strings.HasPrefix(first, "<") {
		return "gives a Gorunfile as the command, not with -f"
	}
	// options only count up to the end of the command
	if i := strings.IndexAny(rest, "|;#`<\""); i >= 0 {
		rest = rest[:i]
	}
	if m := removedFlag.FindStringSubmatch(rest); m != nil {
		return "uses the removed -" + m[1]
	}
	return ""
}

// The docs, recipes and the web UI's help show only commands gorun has.
func TestDocsUseCommands(t *testing.T) {
	files := []string{"../README.md", "../Makefile", "../AGENTS.md", "Gorunfile.empty", "../Dockerfile", "../scripts/install.sh", "web/ui/help.go"}
	for _, glob := range []string{"../docs/*.md", "web/ui/*.templ", "websrv/*.go", "../*.go", "../recipes/*/README.md", "../recipes/*/Gorunfile", "../recipes/README.md", "../recipes/Gorunfile", "../videos/*/narration.py"} {
		matches, _ := filepath.Glob(glob)
		files = append(files, matches...)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := os.Open(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(nil, 1<<20)
		for n := 1; sc.Scan(); n++ {
			if strings.Contains(sc.Text(), "docker run") {
				continue // the image's arguments go to gorun web
			}
			for _, m := range gorunLine.FindAllStringSubmatch(sc.Text(), -1) {
				if why := oldUse(m[1]); why != "" {
					t.Errorf("%s:%d %s: %s", name, n, why, strings.TrimSpace(sc.Text()))
				}
			}
		}
		_ = f.Close()
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

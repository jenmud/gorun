package gorun

import (
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// This file is gorun in a web page (the website's terminal, built by cmd/wasm). A browser can't
// open an SSH connection or start a process, so both are acted out: every server answers, and a
// command prints about what it would, takes a moment and exits as it says. Nothing runs.

// NewSSHClient acts out a connection, and returns no client: tasks then run as local ones do.
func NewSSHClient(ctx context.Context, _ Server) (*ssh.Client, error) {
	return nil, actSleep(ctx, 0.1+rand.Float64()*0.4)
}

// startLocal acts out command on the task's server. A check finds something to do until the task
// has run there once, so a second run finds it unchanged.
func (t *TaskExec) startLocal(ctx context.Context, command string, _ io.Reader) ([]byte, []byte, error) {
	a := actor{ctx: ctx, server: t.target.Name}
	key := t.target.Name + "\t" + t.task.Name
	if t.phase == PhaseCheck && strings.TrimSpace(command) == "false" {
		return nil, nil, actedExit(1) // a task that reports something, so it runs every time
	}
	if t.phase == PhaseCheck && !actExit.MatchString(command) {
		err := actSleep(ctx, 0.05+rand.Float64()*0.15)
		if err == nil && !done(key, false) {
			err = actedExit(1)
		}
		return nil, nil, err
	}
	if t.phase == PhaseRun && os.Getenv("CHAOS") == "1" && rand.IntN(5) == 0 {
		// the page's chaos switch. A task with retries may still get through.
		if err := actSleep(ctx, 0.2+rand.Float64()*0.6); err != nil {
			return nil, nil, err
		}
		return nil, []byte("connection reset by peer\n"), actedExit(1)
	}
	err := a.run(command)
	if err == nil && t.phase == PhaseRun {
		done(key, true)
	}
	return []byte(a.out.String()), []byte(a.err.String()), err
}

// runLocalProbe answers the questions Doctor and the distribution check ask a server.
func runLocalProbe(_ context.Context, command string) (string, int, error) {
	switch {
	case command == osReleaseCommand:
		return "Ubuntu 24.04.1 LTS|ubuntu|debian|24.04\n", 0, nil
	case command == "id -un":
		return "deploy\n", 0, nil
	case strings.HasPrefix(command, "df "):
		return "41% 48211904\n", 0, nil
	case command == "date +%s":
		return strconv.FormatInt(time.Now().Unix(), 10) + "\n", 0, nil
	}
	return "", 0, nil
}

// actedExit is the status an acted-out command exits with.
type actedExit int

func (e actedExit) Error() string   { return fmt.Sprintf("exit status %d", int(e)) }
func (e actedExit) ExitStatus() int { return int(e) }

func actSleep(ctx context.Context, seconds float64) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Duration(seconds * float64(time.Second))):
		return nil
	}
}

// actor acts out one command line on one server.
type actor struct {
	ctx      context.Context
	server   string
	out, err strings.Builder
}

var (
	actSplit    = regexp.MustCompile(`\n|;|&&|\|\|`)
	actQuestion = regexp.MustCompile(`^(!\s*)?(test|\[|\[\[|command -v|which|grep|dpkg -s|dpkg -l|dpkg-query|rpm -q|systemctl is-|id|getent|cmp|diff|pgrep)(\s|$|-|active|enabled)`)
	actExit     = regexp.MustCompile(`\bexit\s+[0-9]`)
	actQuiet    = regexp.MustCompile(`(^|[^2])>\s*/dev/null`)
	actSays     = regexp.MustCompile(`print "([^"]*)"`)
	actEnv      = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*=\S*\s+)+`)
)

// run acts out each statement of command in turn, stopping at one that exits.
func (a *actor) run(command string) error {
	rest := command
	for rest != "" {
		statement, sep := rest, ""
		if at := actSplit.FindStringIndex(maskQuotes(rest)); at != nil {
			statement, sep, rest = rest[:at[0]], rest[at[0]:at[1]], rest[at[1]:]
		} else {
			rest = ""
		}
		statement = strings.TrimSpace(statement)
		for _, word := range []string{"if ", "then ", "else ", "do ", "{ ", "( ", "sudo "} {
			statement = strings.TrimSpace(strings.TrimPrefix(statement, word))
		}
		if sep == "||" && actQuestion.MatchString(statement) {
			continue // is it there already? No, so what follows runs
		}
		err, exits := a.statement(statement)
		switch {
		case exits || a.ctx.Err() != nil:
			return err
		case err != nil && (sep == "" || sep == "\n" || sep == ";") && strings.TrimSpace(rest) == "":
			return err // the last statement's status is the command's
		case err != nil && sep == "&&":
			return err
		case err == nil && sep == "||":
			// what follows || doesn't run: go on after its statement
			at := regexp.MustCompile(`\n|;`).FindStringIndex(maskQuotes(rest))
			if at == nil {
				return nil
			}
			rest = rest[at[1]:]
		}
	}
	return nil
}

// statement acts out one statement. exits is true when it ends the whole command.
func (a *actor) statement(s string) (err error, exits bool) {
	s = actEnv.ReplaceAllString(s, "")
	f := strings.Fields(s)
	if len(f) == 0 || strings.HasPrefix(s, "#") {
		return nil, false
	}
	arg := func(i int) string {
		if i < len(f) {
			return strings.Trim(f[i], `"'`)
		}
		return ""
	}
	last := arg(len(f) - 1)
	switch f[0] {
	case "sleep":
		secs, err := strconv.ParseFloat(strings.TrimSuffix(arg(1), "s"), 64)
		if err != nil {
			secs = 0.2 + rand.Float64()*0.8 // a variable
		}
		return actSleep(a.ctx, min(secs, 8)), false
	case "exit":
		n, _ := strconv.Atoi(arg(1))
		if n == 0 {
			return nil, true
		}
		return actedExit(n), true
	case "true", "set", "cd", "export", "fi", "done", "}", ")", "for", "while", "case", "esac", ":":
		return nil, false
	case "false":
		return actedExit(1), false
	case "echo", "printf":
		a.print(strings.TrimSpace(strings.TrimPrefix(s, f[0])))
		return nil, false
	case "hostname":
		a.out.WriteString(a.server + "\n")
		return nil, false
	case "whoami":
		a.out.WriteString("deploy\n")
		return nil, false
	case "uptime":
		h := fnv.New32a()
		_, _ = h.Write([]byte(a.server))
		n := h.Sum32()
		fmt.Fprintf(&a.out, " %s up %d days,  %d:%02d,  0 users,  load average: 0.%02d, 0.%02d, 0.%02d\n",
			time.Now().Format("15:04:05"), 3+n%200, n%24, n%60, n%40, n%30, n%20)
		return nil, false
	case "date":
		a.out.WriteString(time.Now().UTC().Format(time.UnixDate) + "\n")
		return nil, false
	}
	if actQuestion.MatchString(s) {
		if strings.HasPrefix(s, "systemctl is-active ") && !strings.Contains(s, "--quiet") && !strings.Contains(s, ">") {
			a.out.WriteString("active\n")
		}
		return actSleep(a.ctx, 0.05+rand.Float64()*0.15), false
	}

	// anything else works, after a moment
	if err := actSleep(a.ctx, 0.3+rand.Float64()*1.2); err != nil {
		return err, false
	}
	switch {
	case actQuiet.MatchString(maskQuotes(s)):
		// its output goes nowhere
	case strings.Contains(s, "| awk "):
		// the last message its program prints is the one for when all is well
		if said := actSays.FindAllStringSubmatch(s, -1); len(said) > 0 {
			a.out.WriteString(said[len(said)-1][1] + "\n")
		}
	case f[0] == "df":
		a.out.WriteString("Filesystem     1024-blocks     Used Available Capacity Mounted on\n/dev/sda1         81106868 32893964  48211904      41% /\n")
	case strings.Contains(s, "install"):
		fmt.Fprintf(&a.out, "Setting up %s ...\n", last)
	case strings.HasSuffix(f[0], "apt-get") || f[0] == "apt":
		a.out.WriteString("Reading package lists... Done\n")
	case f[0] == "docker" && arg(1) == "pull":
		fmt.Fprintf(&a.out, "Status: Downloaded newer image for %s\n", last)
	case f[0] == "git":
		a.out.WriteString("Already up to date.\n")
	case f[0] == "curl":
		a.out.WriteString("ok\n")
	}
	return nil, false
}

// print writes echo's text, to stderr when it is sent there. Text sent to a file isn't shown.
func (a *actor) print(text string) {
	w := &a.out
	if at := strings.LastIndex(maskQuotes(text), ">"); at >= 0 {
		target := strings.TrimSpace(text[at+1:])
		if target != "&2" {
			return
		}
		w, text = &a.err, strings.TrimSpace(strings.TrimRight(text[:at], "1>& "))
	}
	if at := strings.Index(maskQuotes(text), "|"); at >= 0 {
		text = strings.TrimSpace(text[:at])
	}
	w.WriteString(strings.NewReplacer(`"`, "", `'`, "", `\n`, "\n").Replace(text) + "\n")
}

var doneMu sync.Mutex

// done reports whether the task key names has run before, and with add remembers that it has. It is
// kept in a file, since each gorun command in the page is a program of its own.
func done(key string, add bool) bool {
	doneMu.Lock()
	defer doneMu.Unlock()
	home, _ := os.UserHomeDir()
	path := filepath.Join(home, ".gorun", "done")
	data, _ := os.ReadFile(path)
	if slices.Contains(strings.Split(string(data), "\n"), key) {
		return true
	}
	if add {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, append(data, key+"\n"...), 0o644)
	}
	return false
}

// maskQuotes is s with what is inside quotes blanked out, so a search skips it. It keeps
// every byte's place.
func maskQuotes(s string) string {
	b, quote := []byte(s), byte(0)
	for i, c := range b {
		switch {
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			b[i] = '_'
		}
	}
	return string(b)
}

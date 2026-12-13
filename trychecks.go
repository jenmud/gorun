package gorun

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
)

// ErrTryFailed is wrapped by the error GenerateTasks returns when its tasks load, but trying
// them with Assistant.Try still failed after asking the model to fix them. The tasks are
// returned with it, for a person to look at.
var ErrTryFailed = errors.New("the tasks load, but trying them failed")

// syntaxShells are the shells whose -n flag reads a command without running it.
var syntaxShells = []string{"sh", "bash", "dash", "zsh", "ksh"}

// templateAction is a {{ ... }} template action, which a shell reads differently than the
// command it renders to.
var templateAction = regexp.MustCompile(`(?s)\{\{.*?\}\}`)

// checkShellSyntax reports the first of t's cmd, check and verify that its shell can't read, as
// sh -n (or the task's own shell's -n) finds. Commands are only read, never run. A command
// run in the remote user's login shell, which is often bash, passes when sh or bash can read
// it; one run through sh (sudo, envvars or a local task) must pass sh. Nothing is checked when
// no such shell is installed here, or the task names a shell that has no -n.
func checkShellSyntax(t Task) error {
	shells := []string{"sh"}
	switch {
	case t.Shell != "":
		fields := strings.Fields(t.Shell)
		name := filepath.Base(fields[0])
		if !slices.Contains(syntaxShells, name) {
			return nil
		}
		shells = []string{fields[0]}
	case !t.Local && !t.Sudo && len(t.EnvVars) == 0:
		shells = []string{"sh", "bash"}
	}
	for _, step := range []struct{ key, command string }{{"cmd", t.Cmd}, {"check", t.Check}, {"verify", t.Verify}} {
		if strings.TrimSpace(step.command) == "" {
			continue
		}
		if msg := shellSyntax(shells, step.command); msg != "" {
			return fmt.Errorf("its %s isn't valid shell: %s", step.key, msg)
		}
	}
	return nil
}

// shellSyntax is what the first of shells says is wrong with command, or "" when any of them
// reads it, or none could be asked.
func shellSyntax(shells []string, command string) string {
	command = templateAction.ReplaceAllString(command, "x")
	first := ""
	for _, sh := range shells {
		path, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		out, err := exec.CommandContext(ctx, path, "-n", "-c", command).CombinedOutput()
		stopped := ctx.Err() != nil
		cancel()
		if err == nil || stopped || !hasExitStatus(err) {
			return "" // it reads, or there's no telling
		}
		if first == "" {
			first = cmp.Or(strings.TrimSpace(string(out)), "syntax error")
		}
	}
	return first
}

// Trial is how the checks of some new tasks went when tried on one server with TryChecks.
type Trial struct {
	Server string       `json:"server"`
	Checks []TriedCheck `json:"checks,omitempty"`
	// Note says why the checks couldn't be tried, or why some of them weren't: the server
	// couldn't be reached, sudo needs a password, or a task runs on another kind of server.
	// Nothing in it is the tasks' fault.
	Note string `json:"note,omitempty"`
}

// TriedCheck is how one task's check went.
type TriedCheck struct {
	Task string `json:"task"`
	// Result is "done" (the check exited 0: nothing to do), "would run" (it exited non-zero, so
	// the task would run), "broken" (it couldn't run as written: a command that isn't there, or
	// a syntax error), or "not run" (it couldn't be tried, see Problem).
	Result   string `json:"result"`
	ExitCode int    `json:"exit_code"`
	Stderr   string `json:"stderr,omitempty"`
	Problem  string `json:"problem,omitempty"`
}

// Tried check results.
const (
	CheckDone     = "done"
	CheckWouldRun = "would run"
	CheckBroken   = "broken"
	CheckNotRun   = "not run"
)

// Err is nil unless a check is broken, and then says which and why, to send back to a model.
func (t *Trial) Err() error {
	if t == nil {
		return nil
	}
	var parts []string
	for _, c := range t.Checks {
		if c.Result == CheckBroken {
			parts = append(parts, fmt.Sprintf("task %s's check %s", c.Task, c.Problem))
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return fmt.Errorf("%w: on %s, %s", ErrTryFailed, t.Server, strings.Join(parts, "; "))
}

// Summary is one line on how the checks went, for a person, with no full stop.
func (t *Trial) Summary() string {
	if t == nil {
		return ""
	}
	count := map[string]int{}
	for _, c := range t.Checks {
		count[c.Result]++
	}
	var parts []string
	for _, r := range []string{CheckBroken, CheckDone, CheckWouldRun, CheckNotRun} {
		if count[r] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count[r], r))
		}
	}
	s := "Checks tried on " + t.Server
	if len(parts) > 0 {
		s += ": " + strings.Join(parts, ", ")
	}
	if t.Note != "" {
		s += ". " + t.Note
	}
	if err := t.Err(); err != nil {
		s += ". " + strings.TrimPrefix(err.Error(), ErrTryFailed.Error()+": ")
	}
	return strings.TrimSuffix(s, ".")
}

// tryTimeout bounds a whole trial: connecting, reading the distribution and every check.
const tryTimeout = 2 * time.Minute

// TryChecks runs only the checks of the tasks in text, Gorunfile TOML such as GenerateTasks
// returns, on the server called server, as a check-only run of c with the tasks added. Nothing
// on the server changes: no copy, cmd or verify runs. The run isn't recorded, published to
// NATS or given to c's OnEvent. A check that exits 126 or 127, or that its shell can't read, is
// broken; see Trial.Err. The error is for tasks that can't be read or a server c doesn't have.
// Tasks that run on another kind of server than server (local = true on one over SSH, or the
// other way round) aren't tried.
func (c *Config) TryChecks(ctx context.Context, text, server string) (*Trial, error) {
	var file struct {
		Tasks map[string]Task `toml:"tasks"`
	}
	if _, err := toml.Decode(text, &file); err != nil {
		return nil, fmt.Errorf("invalid TOML: %w", err)
	}
	i := slices.IndexFunc(c.Servers, func(s Server) bool { return s.Name == server })
	if i < 0 {
		return nil, fmt.Errorf("no server named %q", server)
	}
	s := c.Servers[i]
	trial := &Trial{Server: s.Name}
	if len(file.Tasks) == 0 {
		return trial, nil
	}

	try := *c
	try.Tasks = maps.Clone(c.Tasks)
	if try.Tasks == nil {
		try.Tasks = map[string]Task{}
	}
	var tried, other []string
	for _, name := range sortedKeys(file.Tasks) {
		t := file.Tasks[name]
		t.Name = name
		try.Tasks[name] = t
		if t.Local == s.IsLocal() {
			tried = append(tried, name)
		} else {
			other = append(other, name)
		}
	}
	for _, name := range other {
		trial.Checks = append(trial.Checks, TriedCheck{Task: name, Result: CheckNotRun, Problem: "it runs on another kind of server"})
	}
	if len(tried) == 0 {
		trial.Note = fmt.Sprintf("None of them run on %s.", s.Name)
		return trial, nil
	}
	s.TaskNames = tried
	try.CheckOnly, try.Force, try.SelectedTasks = true, false, nil
	try.Recorder, try.GorunUUID, try.Schedule, try.Title = nil, "", "", "trying generated tasks' checks"
	quietRuns.Store(&try, true)
	defer quietRuns.Delete(&try)

	var mu sync.Mutex
	got := map[string]TaskEvent{}
	serverErr := ""
	try.OnEvent = func(ev any) {
		mu.Lock()
		defer mu.Unlock()
		switch e := ev.(type) {
		case TaskEvent:
			if e.State != TaskRunning && e.State != TaskPending {
				got[e.Task] = e
			}
		case ServerErrorEvent:
			serverErr = errText(e.Err)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, tryTimeout)
	defer cancel()
	err := try.Run(ctx, s)

	mu.Lock()
	defer mu.Unlock()
	switch {
	case serverErr != "":
		trial.Note = "Couldn't try them: " + serverErr
	case err != nil && !errors.Is(err, ErrTasksFailed):
		trial.Note = "Couldn't try them: " + err.Error()
	}
	for _, name := range tried {
		ev, ok := got[name]
		if !ok {
			trial.Checks = append(trial.Checks, TriedCheck{Task: name, Result: CheckNotRun, Problem: "it didn't run"})
			continue
		}
		trial.Checks = append(trial.Checks, triedCheck(name, ev))
	}
	slices.SortStableFunc(trial.Checks, func(a, b TriedCheck) int { return strings.Compare(a.Task, b.Task) })
	return trial, nil
}

// syntaxErrorOutput is what sh, dash and bash print for a command they can't read.
var syntaxErrorOutput = regexp.MustCompile(`(?i)syntax error|unexpected (token|end of file|eof)|unterminated|unmatched`)

// triedCheck is what a check-only run's final event for a task says about its check.
func triedCheck(name string, ev TaskEvent) TriedCheck {
	tc := TriedCheck{Task: name, ExitCode: ev.ExitCode}
	if ev.Check != nil {
		tc.ExitCode, tc.Stderr = ev.Check.ExitCode, clip(strings.TrimSpace(ev.Check.Stderr), 500)
	}
	stderr := tc.Stderr
	switch {
	case ev.State == TaskSkipped:
		tc.Result, tc.Problem = CheckNotRun, cmp.Or(errText(ev.Err), "it was skipped")
	case ev.Check == nil && ev.State == TaskFailed:
		tc.Result, tc.Problem = CheckNotRun, cmp.Or(errText(ev.Err), "it couldn't run")
	case ev.Check == nil:
		tc.Result = CheckWouldRun // no check to run
	case strings.HasPrefix(stderr, "sudo:"):
		// sudo wants a password or a terminal: the server's set-up, not the task
		tc.Result, tc.Problem = CheckNotRun, firstLine(stderr)
	case tc.ExitCode == 127:
		tc.Result, tc.Problem = CheckBroken, "runs a command the server doesn't have (exit 127): "+firstLine(stderr)
	case tc.ExitCode == 126:
		tc.Result, tc.Problem = CheckBroken, "runs something it can't execute (exit 126): "+firstLine(stderr)
	case tc.ExitCode == 2 && syntaxErrorOutput.MatchString(stderr):
		tc.Result, tc.Problem = CheckBroken, "isn't valid shell: "+firstLine(stderr)
	case ev.State == TaskFailed:
		tc.Result, tc.Problem = CheckNotRun, cmp.Or(errText(ev.Err), "it couldn't run")
	case tc.ExitCode == 0:
		tc.Result = CheckDone
	default:
		tc.Result = CheckWouldRun
	}
	return tc
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return clip(line, 200)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

package gorun

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestExtractTasksChecksShellSyntax(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	for _, tc := range []struct {
		name, toml, want string
	}{
		{"valid", `[tasks.a]
check = "test -f /x"
cmd = "if true; then echo hi; fi"
verify = "true"
`, ""},
		{"unclosed if", `[tasks.a]
check = "test -f /x"
cmd = "if true; then echo hi"
verify = "true"
`, "its cmd isn't valid shell"},
		{"bad check", `[tasks.a]
check = "test -f /x &&"
cmd = "true"
verify = "true"
`, "its check isn't valid shell"},
		{"bash-only under sudo runs in sh", `[tasks.a]
sudo = true
check = "diff <(echo a) <(echo a)"
cmd = "true"
verify = "true"
`, "its check isn't valid shell"},
		{"templates are left out", `[tasks.a]
check = "test -f {{ (index .Vars \"f\") }}"
cmd = "true"
verify = "true"
`, ""},
		{"a variant's commands", `[tasks.a]
verify = "true"
[tasks.a.debian]
check = "dpkg -s x"
cmd = "apt-get install -y x |"
`, "task a for debian: its cmd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ExtractTasks(tc.toml, nil)
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("got %v, want no error", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestTryChecks(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	cfg := &Config{
		Servers: []Server{{Name: "local"}},
		Tasks:   map[string]Task{"old": {Name: "old", Local: true, Cmd: "true", Check: "true"}},
	}
	text := `[tasks.done]
local = true
check = "true"
cmd = "true"
verify = "true"

[tasks.todo]
local = true
depends_on = ["old"]
check = "test -f /no/such/file"
cmd = "true"
verify = "true"

[tasks.missing]
local = true
check = "no-such-command-gorun-test"
cmd = "true"
verify = "true"

[tasks.remote]
check = "true"
cmd = "true"
verify = "true"
`
	var events int
	cfg.OnEvent = func(any) { events++ }
	trial, err := cfg.TryChecks(context.Background(), text, "local")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range trial.Checks {
		got[c.Task] = c.Result
	}
	want := map[string]string{"done": CheckDone, "todo": CheckWouldRun, "missing": CheckBroken, "remote": CheckNotRun}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q, want %q (%+v)", k, got[k], v, trial.Checks)
		}
	}
	if events != 0 {
		t.Errorf("the config's OnEvent got %d events", events)
	}
	if _, ok := cfg.Tasks["done"]; ok {
		t.Error("the trial added its tasks to the config")
	}
	if err := trial.Err(); !errors.Is(err, ErrTryFailed) || !strings.Contains(err.Error(), "task missing's check") {
		t.Errorf("Err() = %v", err)
	}
	if s := trial.Summary(); !strings.Contains(s, "1 broken") || !strings.Contains(s, "on local") {
		t.Errorf("Summary() = %q", s)
	}

	if _, err := cfg.TryChecks(context.Background(), text, "nope"); err == nil {
		t.Error("a server the config doesn't have was tried")
	}
}

func TestGenerateTasksTries(t *testing.T) {
	replies := []string{
		"[tasks.a]\ncheck = \"nope\"\ncmd = \"true\"\nverify = \"true\"\n",
		"[tasks.a]\ncheck = \"true\"\ncmd = \"true\"\nverify = \"true\"\n",
	}
	var asked []ChatMessage
	eng := engineFunc(func(_ context.Context, ms []ChatMessage) (string, error) {
		asked = ms
		r := replies[0]
		replies = replies[1:]
		return r, nil
	})
	a := Assistant{Engine: eng, Try: func(_ context.Context, tasks string) error {
		if strings.Contains(tasks, `"nope"`) {
			return errors.Join(ErrTryFailed, errors.New("task a's check runs a command the server doesn't have"))
		}
		return nil
	}}
	text, err := a.GenerateTasks(context.Background(), "do a", nil)
	if err != nil || !strings.Contains(text, `check = "true"`) {
		t.Fatalf("got %q, %v", text, err)
	}
	if last := asked[len(asked)-1].Content; !strings.HasPrefix(last, "That doesn't work: ") {
		t.Errorf("the repair asked %q", last)
	}

	// still failing: the last tasks that loaded come back, with the error
	replies = []string{replies0, replies0, replies0}
	text, err = a.GenerateTasks(context.Background(), "do a", nil)
	if !errors.Is(err, ErrTryFailed) || text == "" {
		t.Fatalf("got %q, %v", text, err)
	}
}

const replies0 = "[tasks.a]\ncheck = \"nope\"\ncmd = \"true\"\nverify = \"true\"\n"

type engineFunc func(context.Context, []ChatMessage) (string, error)

func (f engineFunc) Chat(ctx context.Context, ms []ChatMessage) (string, error) { return f(ctx, ms) }

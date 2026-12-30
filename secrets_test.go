package gorun

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

const testKey = "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjE=\nit's $HOME \\n line\n-----END OPENSSH PRIVATE KEY-----"

// savedSecrets is a Config.Secrets that has these.
func savedSecrets(m map[string]string) SecretFunc {
	return func(name string) (string, bool, error) {
		v, ok := m[name]
		return v, ok, nil
	}
}

// runWithSecrets runs a Gorunfile and returns everything it reported, as JSON, its log, its last
// event for each task, and its error.
func runWithSecrets(t *testing.T, gorunfile string, secrets SecretFunc) (reported, logged string, tasks map[string]TaskEvent, err error) {
	t.Helper()
	t.Setenv("GORUN_SKIP_NATS", "1")
	var log bytes.Buffer
	old := LogOutput()
	SetLogOutput(&lockedWriter{w: &log})
	defer SetLogOutput(old)
	cfg := &Config{Secrets: secrets}
	if err := cfg.Load(strings.NewReader(gorunfile)); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var all bytes.Buffer
	tasks = map[string]TaskEvent{}
	cfg.OnEvent = func(ev any) {
		mu.Lock()
		defer mu.Unlock()
		data, err := json.Marshal(ev)
		if err != nil {
			t.Error(err)
		}
		all.Write(append(data, '\n'))
		if e, ok := ev.(TaskEvent); ok {
			tasks[e.Task] = e
		}
	}
	err = cfg.Run(context.Background())
	return all.String(), log.String(), tasks, err
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// A saved secret reaches the task whole, and nothing the run reports or logs shows it.
func TestSavedSecretsReachTasksAndStayHidden(t *testing.T) {
	const password, token = "p@ss'w/rd & co", "env-token-123"
	t.Setenv("MY_TOKEN", token)
	t.Setenv("DB_PASSWORD", "the environment's, which the saved one beats")
	dir := t.TempDir()
	reported, logged, tasks, err := runWithSecrets(t, `
log_level = "debug"
[servers.hosts.here]
tasks = ["print", "key", "templated", "fails"]
envvars = { DB = "$DB_PASSWORD" }
[tasks.print]
local = true
cmd = 'printf %s "$DB" > `+dir+`/db; echo "db=$DB token=$TOKEN"; printf %s "$DB" | base64; echo "$DB" >&2'
check = 'echo "checking $DB"; false'
verify = 'echo "verified $DB"'
envvars = { TOKEN = "${MY_TOKEN}" }
[tasks.key]
local = true
cmd = 'printf %s "$KEY" > `+dir+`/key; printf %s "$KEY"'
envvars = { KEY = "$deploy_key" }
[tasks.templated]
local = true
cmd = "echo {{ index .EnvVars \"DB\" | printf \"%q\" }}"
description = "says hello"
vars = { url = "postgres://app:{{ index .EnvVars \"DB\" }}@db" }
[tasks.fails]
local = true
cmd = 'echo "no login for $DB" >&2; exit 3'
`, savedSecrets(map[string]string{"DB_PASSWORD": password, "DEPLOY_KEY": testKey}))
	if !errors.Is(err, ErrTasksFailed) {
		t.Fatalf("Run = %v, want only fails to fail", err)
	}
	for file, want := range map[string]string{"db": password, "key": testKey} {
		if got, _ := os.ReadFile(filepath.Join(dir, file)); string(got) != want {
			t.Errorf("the task got %q, want %q", got, want)
		}
	}
	for _, bad := range []string{password, token, "w/rd", "b3BlbnNzaC1rZXktdjE=", "it's $HOME", base64.StdEncoding.EncodeToString([]byte(password))} {
		if strings.Contains(reported, bad) {
			t.Errorf("the events show %q:\n%s", bad, reported)
		}
		if strings.Contains(logged, bad) {
			t.Errorf("the log shows %q:\n%s", bad, logged)
		}
	}
	if got := tasks["print"]; !strings.Contains(got.Stdout, "db=*** token=***") || strings.TrimSpace(got.Stderr) != "***" || got.EnvVars["TOKEN"] != "${MY_TOKEN}" {
		t.Errorf("print = %q, %q, %v", got.Stdout, got.Stderr, got.EnvVars)
	}
	if got := tasks["fails"]; got.ExitCode != 3 || !strings.Contains(got.Stderr, "no login for ***") {
		t.Errorf("fails = %d %q", got.ExitCode, got.Stderr)
	}
}

// Ordinary variables from the environment aren't hidden, nor short ones with a secret's name.
func TestOrdinaryVariablesAreNotHidden(t *testing.T) {
	t.Setenv("APP_REGION", "eu-west-1-region")
	t.Setenv("SKIP_TOKEN", "true")
	_, _, tasks, err := runWithSecrets(t, `
[servers.hosts.here]
tasks = ["a"]
[tasks.a]
local = true
cmd = 'echo "$R $S"'
envvars = { R = "$APP_REGION", S = "$SKIP_TOKEN" }
`, nil)
	if err != nil || tasks["a"].Stdout != "eu-west-1-region true\n" {
		t.Errorf("stdout = %q, %v", tasks["a"].Stdout, err)
	}
}

// A secret that is saved but can't be read stops the run before anything starts, unless gorun's
// environment has it too.
func TestUnreadableSecretStopsTheRun(t *testing.T) {
	broken := func(string) (string, bool, error) { return "", false, errors.New("the key is missing") }
	const gorunfile = `
[servers.hosts.here]
tasks = ["a"]
[tasks.a]
local = true
cmd = "true"
envvars = { P = "$GORUN_TEST_PW" }
`
	reported, _, _, err := runWithSecrets(t, gorunfile, broken)
	if err == nil || !strings.Contains(err.Error(), "secret GORUN_TEST_PW: the key is missing") || reported != "" {
		t.Errorf("Run = %v, with events %q", err, reported)
	}
	t.Setenv("GORUN_TEST_PW", "from the environment")
	if _, _, _, err := runWithSecrets(t, gorunfile, broken); err != nil {
		t.Errorf("with the variable set, Run = %v", err)
	}
}

// A failed task says which of the values its command uses were empty.
func TestFailedTaskNamesTheEmptySecret(t *testing.T) {
	_, _, tasks, _ := runWithSecrets(t, `
[servers.hosts.here]
tasks = ["login", "other"]
[tasks.login]
local = true
cmd = 'echo refused >&2; test -n "$TOKEN"'
envvars = { TOKEN = "$GORUN_TEST_UNSET", UNUSED = "$GORUN_TEST_UNUSED" }
[tasks.other]
local = true
cmd = 'test -z "$TOKEN"'
envvars = { TOKEN = "$GORUN_TEST_UNSET" }
`, savedSecrets(nil))
	if got := tasks["login"].Stderr; !strings.Contains(got, "refused\ngorun: $GORUN_TEST_UNSET was empty") || strings.Contains(got, "UNUSED") {
		t.Errorf("stderr = %q", got)
	}
	if got := tasks["other"]; got.State != TaskDone || got.Stderr != "" {
		t.Errorf("a task that passed = %v %q", got.State, got.Stderr)
	}
}

func TestSSHPasswordFromASecret(t *testing.T) {
	saved := savedSecrets(map[string]string{"WEB_PASSWORD": "from-the-store"})
	for written, want := range map[string]string{
		"$WEB_PASSWORD": "from-the-store", "${web_password}": "from-the-store",
		"pa$$word": "pa$$word", "$ecret!": "$ecret!", "plain": "plain", "x$WEB_PASSWORD": "x$WEB_PASSWORD",
	} {
		s := Server{SSH: SSH{Password: written}, lookup: saved}
		if got, unset, err := s.password(); got != want || unset != "" || err != nil {
			t.Errorf("password %q = %q, %q, %v; want %q", written, got, unset, err, want)
		}
	}
	s := Server{SSH: SSH{Password: "$GORUN_NOT_SAVED"}, lookup: saved}
	if got, unset, _ := s.password(); got != "$GORUN_NOT_SAVED" || unset != "GORUN_NOT_SAVED" {
		t.Errorf("nothing saved = %q, %q", got, unset)
	}
}

func TestSecretRefsAndLint(t *testing.T) {
	cfg := &Config{Secrets: savedSecrets(map[string]string{"SAVED": "xxxx"})}
	err := cfg.Load(strings.NewReader(`
envvars = { ALL = "$SAVED", COST = "$$5" }
[server_groups.web]
envvars = { G = "${GORUN_TEST_GROUP}" }
[servers.hosts.w1]
hostname = "10.0.0.1"
groups = ["web"]
tasks = ["a"]
envvars = { S = "$GORUN_TEST_SERVER" }
ssh = { username = "u", password = "$SAVED" }
[servers.hosts.w2]
hostname = "10.0.0.2"
tasks = ["a"]
ssh = { username = "u", password = "written-out" }
[tasks.a]
cmd = "true"
envvars = { T = "$GORUN_TEST_SERVER" }
[tasks.a.redhat]
envvars = { R = "$SAVED" }
`))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range cfg.SecretRefs() {
		got[r.Name] = strings.Join(r.UsedBy, ", ")
	}
	want := map[string]string{"SAVED": "every task, task a, server w1", "GORUN_TEST_GROUP": "group web", "GORUN_TEST_SERVER": "task a, server w1"}
	if len(got) != len(want) {
		t.Errorf("refs = %v, want %v", got, want)
	}
	for name, by := range want {
		if got[name] != by {
			t.Errorf("%s is used by %q, want %q", name, got[name], by)
		}
	}
	missing := func() (names []string) {
		for _, f := range cfg.Lint() {
			if f.Kind == "secret" {
				names = append(names, f.Name)
			}
			if f.Name == "w1" && strings.Contains(f.Message, "password") {
				t.Errorf("a password that names a secret was flagged: %s", f.Message)
			}
		}
		return names
	}
	if got := missing(); !slices.Equal(got, []string{"GORUN_TEST_GROUP", "GORUN_TEST_SERVER"}) {
		t.Errorf("lint says %v are missing", got)
	}
	cfg.Secrets = nil
	if got := missing(); got != nil {
		t.Errorf("with no secrets at hand, lint says %v are missing", got)
	}
}

// Hiding the longest first leaves no tail of a secret that starts with another.
func TestHidesOverlappingSecrets(t *testing.T) {
	r := newRunSecrets(savedSecrets(map[string]string{"A": "pass", "B": "password1"}))
	r.expand("X", "$A $B")
	if got := r.text("password1 pass"); got != "*** ***" {
		t.Errorf("text = %q", got)
	}
}

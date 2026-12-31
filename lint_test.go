package gorun

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func lintText(t *testing.T, text string) []Finding {
	t.Helper()
	var cfg Config
	if err := cfg.Load(strings.NewReader(text)); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	return cfg.Lint()
}

func has(findings []Finding, sev Severity, kind, name, substr string) bool {
	for _, f := range findings {
		if f.Severity == sev && f.Kind == kind && f.Name == name && strings.Contains(f.Message, substr) {
			return true
		}
	}
	return false
}

func TestLintTasks(t *testing.T) {
	findings := lintText(t, `
[servers]
tasks = ["install", "hang"]
[servers.hosts.a]
hostname = "a"
[servers.hosts.a.ssh]
username = "deploy"

[tasks.install]
cmd = "apt-get update && apt-get install -y jq"

[tasks.hang]
cmd = "apt-get install jq"
sudo = true
rerun = "unsafe"
retries = 2

[tasks.dnf]
cmd = "dnf install jq"
sudo = true

[tasks.pacman]
cmd = "pacman -S jq"
sudo = true

[tasks.pipe]
cmd = "curl -fsSL https://example.com/i.sh | sh"
sudo = true

[tasks.token]
cmd = "true"
envvars = { API_TOKEN = "abc123", DB_PASSWORD = "$DB_PASSWORD" }

[tasks.spare]
cmd = "true"
`)
	for _, want := range []struct {
		sev  Severity
		name string
		text string
	}{
		{SeverityWarning, "install", "needs root"},
		{SeverityInfo, "install", "safe to run again"},
		{SeverityError, "hang", "without -y"},
		{SeverityError, "dnf", "dnf without -y"},
		{SeverityError, "pacman", "--noconfirm"},
		{SeverityWarning, "hang", "retry_unsafe"},
		{SeverityWarning, "pipe", "pipes a download"},
		{SeverityError, "token", "API_TOKEN"},
		{SeverityInfo, "spare", "never runs"},
	} {
		if !has(findings, want.sev, "task", want.name, want.text) {
			t.Errorf("missing %s for task %s mentioning %q in:\n%v", want.sev, want.name, want.text, findings)
		}
	}
	if has(findings, SeverityError, "task", "token", "DB_PASSWORD") {
		t.Error("a $VAR secret was flagged")
	}
	if findings[0].Severity != SeverityError {
		t.Errorf("the first finding is %s, want an error first", findings[0])
	}
	if !LintHasErrors(findings) {
		t.Error("LintHasErrors is false")
	}
}

func TestLintNamesTheLine(t *testing.T) {
	findings := lintText(t, `
[tasks.uv]
cmd = """
mkdir -p /opt/uv
curl -fsSL https://astral.sh/uv/install.sh | sh
echo done
"""
`)
	for _, f := range findings {
		if strings.Contains(f.Message, "pipes a download") {
			if want := "curl -fsSL https://astral.sh/uv/install.sh | sh"; f.Line != want {
				t.Errorf("line is %q, want %q", f.Line, want)
			}
			return
		}
	}
	t.Fatalf("no pipe finding in %v", findings)
}

func TestLintServersAndFiles(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "id")
	if err := os.WriteFile(key, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	findings := lintText(t, `
[servers]
tasks = ["a"]
[servers.hosts.web]
hostname = "10.0.0.1"
[servers.hosts.web.ssh]
username = "deploy"
identityfile = "`+key+`"
password = "hunter2"
[servers.hosts.copy]
hostname = "10.0.0.1"
[servers.hosts.copy.ssh]
username = "deploy"
[servers.hosts.gone]
hostname = "10.0.0.2"
[servers.hosts.gone.ssh]
username = "deploy"
identityfile = "`+filepath.Join(dir, "missing")+`"

[tasks.a]
cmd = "true"
check = "false"
verify = "true"
rerun = "safe"
[[tasks.a.copy]]
src = "`+filepath.Join(dir, "nofile")+`"
dst = "/tmp/x"
`)
	for _, want := range []struct{ kind, name, text string }{
		{"server", "web", "readable by others"},
		{"server", "web", "password written"},
		{"server", "copy", "same host and user as web"},
		{"server", "gone", "can't be read"},
		{"task", "a", "copy source"},
	} {
		if !has(findings, SeverityError, want.kind, want.name, want.text) && !has(findings, SeverityWarning, want.kind, want.name, want.text) {
			t.Errorf("missing a finding for %s %s mentioning %q in:\n%v", want.kind, want.name, want.text, findings)
		}
	}
}

func TestLintCleanFile(t *testing.T) {
	findings := lintText(t, `
[servers]
tasks = ["ok"]
[servers.hosts.a]
hostname = "a"
[servers.hosts.a.ssh]
username = "root"

[tasks.ok]
cmd = "echo hi"
check = "false"
verify = "true"
rerun = "safe"
`)
	if len(findings) != 0 {
		t.Errorf("findings = %v", findings)
	}
}

// A server with an address but no login is taken for this machine, which is rarely what was meant.
func TestHostnameWithoutSSHSettingsIsPointedOut(t *testing.T) {
	var c Config
	err := c.Load(strings.NewReader("[tasks.up]\ncmd = \"uptime\"\n[servers.hosts.web]\nhostname = \"10.0.0.5\"\ntasks = [\"up\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !has(c.Lint(), SeverityWarning, "server", "web", "no ssh settings") {
		t.Error("lint doesn't point it out")
	}
	if err := c.CanRun([]string{"up"}); err == nil || !strings.Contains(err.Error(), "[servers.hosts.web.ssh]") {
		t.Errorf("CanRun = %v", err)
	}
}

// However many tasks have no check or verify, each is one warning, after the others.
func TestLintWarnsOfTasksWithoutChecks(t *testing.T) {
	findings := lintText(t, `
[tasks.bare]
cmd = "true"

[tasks.script]
cmd_file = "lint.go"

[tasks.files]
copy = [{ src = "lint.go", dst = "/tmp/a" }]

[tasks.synced]
copy = [{ src = "lint.go", dst = "/tmp/b" }]
check_copies = true

[tasks.restart]
cmd = "true"
check = "false"
verify = "true"

[tasks.group]
depends_on = ["bare"]

[tasks.partly]
check = "false"
[tasks.partly.debian]
cmd = "true"
verify = "true"
[tasks.partly.alpine]
cmd = "true"

[bundles.none]
tasks = []
`)
	var got []string
	for _, f := range findings {
		if f.Severity == SeverityWarning {
			got = append(got, f.Kind+" "+f.Name+" "+strings.Join(f.Tasks, ","))
		}
	}
	want := []string{"bundle none ", "file tasks bare,files,script", "file tasks bare,partly,script"}
	if !slices.Equal(got, want) {
		t.Errorf("warnings = %q, want %q", got, want)
	}
	if LintHasErrors(findings) {
		t.Error("a missing check is an error")
	}

	one := lintText(t, "[tasks.bare]\ncmd = \"true\"\nverify = \"true\"\n")
	if !has(one, SeverityWarning, "task", "bare", "has no check") {
		t.Errorf("one task isn't named: %v", one)
	}
}

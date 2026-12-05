package gorun

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
)

func TestForOSLaysTheVariantOverTheTask(t *testing.T) {
	yes := true
	task := Task{Name: "web", Cmd: "echo base", Check: "true", EnvVars: map[string]string{"A": "1", "B": "1"},
		RedHat: &TaskVariant{Cmd: "dnf install -y nginx", Sudo: &yes, EnvVars: map[string]string{"B": "2"}}}

	got, err := task.ForOS(OS{ID: "rocky", Family: FamilyRedHat})
	if err != nil {
		t.Fatal(err)
	}
	if got.Cmd != "dnf install -y nginx" || !got.Sudo || got.Check != "true" || got.Variant != FamilyRedHat {
		t.Errorf("redhat: got cmd %q sudo %v check %q variant %q", got.Cmd, got.Sudo, got.Check, got.Variant)
	}
	if got.EnvVars["A"] != "1" || got.EnvVars["B"] != "2" {
		t.Errorf("envvars should merge, the variant's winning: %v", got.EnvVars)
	}
	if task.EnvVars["B"] != "1" {
		t.Error("ForOS changed the shared task's envvars")
	}
	if got.HasVariants() {
		t.Error("the result should have no variants left")
	}

	// a family without a variant uses the task's own settings
	got, err = task.ForOS(OS{ID: "ubuntu", Family: FamilyDebian})
	if err != nil || got.Cmd != "echo base" || got.Variant != "" {
		t.Errorf("debian: got %q, variant %q, err %v", got.Cmd, got.Variant, err)
	}
}

func TestForOSWithoutACommandForTheFamily(t *testing.T) {
	task := Task{Name: "web", Debian: &TaskVariant{Cmd: "apt-get install -y nginx"}, RedHat: &TaskVariant{Cmd: "dnf install -y nginx"}}
	_, err := task.ForOS(OS{ID: "alpine", Name: "Alpine Linux v3.20", Family: FamilyAlpine})
	if err == nil {
		t.Fatal("want an error: the task has no command for Alpine")
	}
	for _, want := range []string{"Alpine Linux v3.20", "Ubuntu, Debian", "[tasks.web.alpine]"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err, want)
		}
	}
}

func TestNeedsOS(t *testing.T) {
	cases := []struct {
		name string
		task Task
		want bool
	}{
		{"plain", Task{Cmd: "echo {{.Name}}"}, false},
		{"variant", Task{Arch: &TaskVariant{Cmd: "pacman -S nginx"}}, true},
		{"template uses .OS", Task{Cmd: "echo {{.OS.Family}}"}, true},
		{"raw", Task{Cmd: "echo {{.OS.Family}}", Raw: true}, false},
		{"no template", Task{Cmd: "echo .OS"}, false},
	}
	for _, c := range cases {
		if got := c.task.NeedsOS(); got != c.want {
			t.Errorf("%s: NeedsOS = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestServerOS(t *testing.T) {
	fake := func(out string, code int, err error) probe {
		return func(context.Context, string) (string, int, error) { return out, code, err }
	}
	sys, err := serverOS(context.Background(), Server{Name: "a"}, fake("Rocky Linux 9.4 (Blue Onyx)|rocky|rhel centos fedora|9.4\n", 0, nil))
	if err != nil {
		t.Fatal(err)
	}
	if sys.Family != FamilyRedHat || sys.Version != "9.4" || sys.String() != "Rocky Linux 9.4 (Blue Onyx)" {
		t.Errorf("got %+v", sys)
	}

	// an ID gorun doesn't know falls back on ID_LIKE
	sys, _ = serverOS(context.Background(), Server{Name: "a"}, fake("Zorin OS 17|zorin|ubuntu debian|17", 0, nil))
	if sys.Family != FamilyDebian {
		t.Errorf("zorin should be debian by ID_LIKE, got %q", sys.Family)
	}

	// distro wins, and nothing is read
	sys, err = serverOS(context.Background(), Server{Name: "a", Distro: "alpine"}, fake("", 0, errors.New("must not run")))
	if err != nil || sys.Family != FamilyAlpine {
		t.Errorf("distro: got %+v, %v", sys, err)
	}

	_, err = serverOS(context.Background(), Server{Name: "box"}, fake("", 1, nil))
	if err == nil || !strings.Contains(err.Error(), "distro") {
		t.Errorf("an unreadable os-release should suggest distro, got %v", err)
	}
}

func TestVariantKeysLoad(t *testing.T) {
	cases := []struct{ name, text, want string }{
		{"distro id as a table", "[tasks.web]\ncmd = \"x\"\n[tasks.web.ubuntu]\ncmd = \"y\"\n", "[tasks.web.debian]"},
		{"unknown distro", "[servers.hosts.a]\ndistro = \"plan9\"\n", "plan9"},
		{"unknown group distro", "[server_groups.g]\ndistro = \"plan9\"\n", "plan9"},
		{"cmd and cmd_file", "[tasks.web.debian]\ncmd = \"x\"\ncmd_file = \"y\"\n", "both cmd and cmd_file"},
	}
	for _, c := range cases {
		var cfg Config
		err := cfg.Load(strings.NewReader(c.text))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error mentioning %q", c.name, err, c.want)
		}
	}

	var cfg Config
	text := "[server_groups.g]\ndistro = \"rocky\"\n[servers.hosts.a]\ngroups = [\"g\"]\n[servers.hosts.b]\ngroups = [\"g\"]\ndistro = \"ubuntu\"\n" +
		"[tasks.web.debian]\ncmd = \"apt-get install -y nginx\"\n[tasks.web.redhat]\ncmd = \"dnf install -y nginx\"\nsudo = true\n"
	if err := cfg.Load(strings.NewReader(text)); err != nil {
		t.Fatal(err)
	}
	for _, s := range cfg.Servers {
		want := map[string]string{"a": "rocky", "b": "ubuntu"}[s.Name]
		if s.Distro != want {
			t.Errorf("server %s distro %q, want %q (a group's distro, the server's own winning)", s.Name, s.Distro, want)
		}
	}
	if fams := cfg.Tasks["web"].VariantFamilies(); strings.Join(fams, ",") != "debian,redhat" {
		t.Errorf("variants %v", fams)
	}
}

// runEvents runs cfg and returns its final task events by task name.
func runEvents(t *testing.T, cfg *Config) (map[string]TaskEvent, error) {
	t.Helper()
	var mu sync.Mutex
	got := map[string]TaskEvent{}
	cfg.OnEvent = func(e any) {
		if ev, ok := e.(TaskEvent); ok && ev.State != TaskRunning {
			mu.Lock()
			got[ev.Task] = ev
			mu.Unlock()
		}
	}
	err := cfg.Run(context.Background())
	return got, err
}

func TestRunPicksEachServersVariant(t *testing.T) {
	quietLogs(t)
	var cfg Config
	text := `
[servers.hosts.deb]
distro = "ubuntu"
tasks = ["web", "plain"]
[servers.hosts.alp]
distro = "alpine"
tasks = ["web", "plain"]

[tasks.web]
local = true
cmd = "echo base {{.OS.Family}}"
[tasks.web.debian]
cmd = "echo apt {{.Name}} {{.OS.ID}}"

[tasks.plain]
local = true
cmd = "echo plain"
`
	if err := cfg.Load(strings.NewReader(text)); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	out := map[string]TaskEvent{}
	cfg.OnEvent = func(e any) {
		if ev, ok := e.(TaskEvent); ok && ev.State == TaskDone {
			mu.Lock()
			out[ev.Server+"/"+ev.Task] = ev
			mu.Unlock()
		}
	}
	if err := cfg.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	checks := map[string]struct{ stdout, variant, os string }{
		"deb/web":   {"apt deb ubuntu", "debian", "ubuntu"},
		"alp/web":   {"base alpine", "", "alpine"},
		"deb/plain": {"plain", "", "ubuntu"},
	}
	for key, want := range checks {
		ev := out[key]
		if strings.TrimSpace(ev.Stdout) != want.stdout || ev.Variant != want.variant || ev.OS != want.os {
			t.Errorf("%s: stdout %q variant %q os %q, want %+v", key, ev.Stdout, ev.Variant, ev.OS, want)
		}
	}
}

func TestRunFailsAServerWithoutItsVariant(t *testing.T) {
	quietLogs(t)
	var cfg Config
	text := `
[servers.hosts.alp]
distro = "alpine"
tasks = ["web"]
[tasks.web]
local = true
[tasks.web.debian]
cmd = "echo apt"
`
	if err := cfg.Load(strings.NewReader(text)); err != nil {
		t.Fatal(err)
	}
	var serverErr error
	cfg.OnEvent = func(e any) {
		if ev, ok := e.(ServerErrorEvent); ok {
			serverErr = ev.Err
		}
	}
	if err := cfg.Run(context.Background()); err == nil {
		t.Fatal("the run should fail")
	}
	if serverErr == nil || !strings.Contains(serverErr.Error(), "no command for alpine") {
		t.Errorf("server error %v should say the task has no command for alpine", serverErr)
	}
}

// A Gorunfile from before variants runs as it did: nothing reads the server's distribution.
func TestOldGorunfileReadsNoDistro(t *testing.T) {
	quietLogs(t)
	var cfg Config
	text := `
[servers.hosts.local]
tasks = ["a", "b"]
[tasks.a]
local = true
cmd = "echo {{.Name}}"
[tasks.b]
local = true
cmd = "echo b"
check = "false"
depends_on = ["a"]
`
	if err := cfg.Load(strings.NewReader(text)); err != nil {
		t.Fatal(err)
	}
	got, err := runEvents(t, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	for name, ev := range got {
		if ev.OS != "" || ev.Variant != "" {
			t.Errorf("%s: os %q variant %q, want neither: the distribution shouldn't be read", name, ev.OS, ev.Variant)
		}
	}
	if strings.TrimSpace(got["a"].Stdout) != "local" {
		t.Errorf("a printed %q", got["a"].Stdout)
	}
}

func TestRunStopsOnAVariantTemplateMistake(t *testing.T) {
	quietLogs(t)
	var cfg Config
	text := `
[servers.hosts.alp]
distro = "alpine"
tasks = ["web"]
[tasks.web]
local = true
cmd = "echo"
[tasks.web.redhat]
cmd = "echo {{.Name"
`
	if err := cfg.Load(strings.NewReader(text)); err != nil {
		t.Fatal(err)
	}
	ran := false
	cfg.OnEvent = func(e any) {
		if _, ok := e.(ProcessStartedEvent); ok {
			ran = true
		}
	}
	if err := cfg.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "web") {
		t.Errorf("want the template mistake before the run, got %v", err)
	}
	if ran {
		t.Error("the run started")
	}
}

func quietLogs(t *testing.T) {
	t.Helper()
	old := logOutput
	SetLogOutput(io.Discard)
	t.Cleanup(func() { SetLogOutput(old) })
}

func TestLintChecksEachVariant(t *testing.T) {
	findings := lintText(t, `
[servers.hosts.box]
hostname = "10.0.0.9"
distro = "alpine"
tasks = ["web"]
[servers.hosts.box.ssh]
username = "deploy"

[tasks.web]
rerun = "safe"
check = "true"
verify = "true"
sudo = true
[tasks.web.debian]
cmd = "apt-get install nginx"
[tasks.web.redhat]
cmd = "apt-get install -y nginx"
`)
	for _, want := range []struct{ kind, name, text string }{
		{"task", "web", "runs apt-get without -y"},
		{"task", "web", "its redhat part uses Ubuntu, Debian's tools"},
		{"server", "box", "runs Alpine, but task web has no command for it"},
	} {
		sev := SeverityWarning
		if strings.Contains(want.text, "without -y") {
			sev = SeverityError
		}
		if !has(findings, sev, want.kind, want.name, want.text) {
			t.Errorf("no %q in %v", want.text, findings)
		}
	}
}

func TestDoctorVariantCheck(t *testing.T) {
	tasks := []Task{
		{Name: "plain", Cmd: "true"},
		{Name: "web", Debian: &TaskVariant{Cmd: "apt-get install -y nginx"}},
		{Name: "tz", Cmd: "ln -sf x /etc/localtime", Debian: &TaskVariant{Cmd: "timedatectl set-timezone x"}},
	}
	var got []DoctorCheck
	add := func(name string, st DoctorStatus, detail, fix string) {
		got = append(got, DoctorCheck{name, st, detail, fix})
	}
	variantCheck(tasks, FamilyAlpine, add)
	if len(got) != 1 || got[0].Status != DoctorFail || !strings.Contains(got[0].Detail, "web has no command for Alpine") {
		t.Errorf("alpine: %+v", got)
	}
	got = nil
	variantCheck(tasks, FamilyDebian, add)
	if len(got) != 1 || got[0].Status != DoctorOK {
		t.Errorf("debian: %+v", got)
	}
	got = nil
	variantCheck(tasks[:1], FamilyAlpine, add)
	if len(got) != 0 {
		t.Errorf("no variant tasks should add no check: %+v", got)
	}
}

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jenmud/gorun"
)

func TestParseAdd(t *testing.T) {
	e, err := parseAdd("package:pkg=jq,name=jq")
	if err != nil || e.ID != "package" || e.Params["pkg"] != "jq" || e.Params["name"] != "jq" {
		t.Errorf("parseAdd = %+v, %v", e, err)
	}
	if e, err := parseAdd("package:jq"); err != nil || e.Params["pkg"] != "jq" {
		t.Errorf("a value alone: %+v, %v", e, err)
	}
	for _, id := range []string{"nginx", "packge"} {
		want := map[string]string{"nginx": "gorun add package:nginx", "packge": "did you mean package?"}[id]
		if _, err := parseAdd(id); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", id, err, want)
		}
	}
	for _, bad := range []string{"nope", "package:pkg", "package:=x"} {
		if _, err := parseAdd(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// stubInit replaces the wizard's SSH check with check, and its dry run with one that counts.
func stubInit(t *testing.T, check func(call int, spec gorun.InitSpec) []gorun.DoctorReport) *int {
	t.Helper()
	oldCheck, oldDry := initCheck, initDryRun
	t.Cleanup(func() { initCheck, initDryRun = oldCheck, oldDry })
	calls, dry := 0, 0
	initCheck = func(_ context.Context, spec gorun.InitSpec, onReport func(gorun.DoctorReport)) ([]gorun.DoctorReport, error) {
		calls++
		reports := check(calls, spec)
		for _, r := range reports {
			onReport(r)
		}
		return reports, nil
	}
	initDryRun = func(string) error { dry++; return nil }
	return &dry
}

// reachable is a doctor report for a server that answered and runs family.
func reachable(name, family string) gorun.DoctorReport {
	return gorun.DoctorReport{Server: name, Address: name + ":22", Family: family, Checks: []gorun.DoctorCheck{
		{Name: "connect", Status: gorun.DoctorOK}, {Name: "system", Status: gorun.DoctorOK, Detail: "Ubuntu 24.04 LTS: fits"}}}
}

// The wizard asks for what the flags left out, and writes a Gorunfile that loads.
func TestRunInitWizard(t *testing.T) {
	dry := stubInit(t, func(_ int, spec gorun.InitSpec) []gorun.DoctorReport {
		var out []gorun.DoctorReport
		for _, s := range spec.Servers {
			out = append(out, reachable(s.Name, ""))
		}
		return out
	})
	path := filepath.Join(t.TempDir(), "Gorunfile")
	answers := strings.Join([]string{
		"Shop",                // title
		"web1=10.0.0.5, web2", // servers
		"deploy",              // user
		"",                    // key
		"6 2",                 // catalog picks: auto-updates and service
		"", "nginx",           // the package has no default, so it is asked for again
		"",
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := runInit(context.Background(), strings.NewReader(answers), &out, path, initFlags{}, true); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	var cfg gorun.Config
	if err := cfg.LoadFile(path); err != nil {
		t.Fatal(err)
	}
	if cfg.Title != "Shop" || len(cfg.Servers) != 2 || len(cfg.Tasks) == 0 {
		t.Errorf("title %q, %d servers, %d tasks", cfg.Title, len(cfg.Servers), len(cfg.Tasks))
	}
	// it doesn't ask for a distribution: each task has every distribution's part
	install := cfg.Tasks["nginx-install"]
	if install.RedHat == nil || !strings.Contains(install.RedHat.Cmd, "dnf install -y nginx") || install.Alpine == nil || install.Debian == nil {
		t.Errorf("nginx-install should have every distribution's part: %+v", install)
	}
	if updates := cfg.Tasks["auto-updates"]; updates.RedHat == nil || updates.Alpine != nil || updates.Cmd != "" {
		t.Errorf("auto-updates should have parts for Debian and Red Hat only: %+v", updates)
	}
	if family, ok := cfg.DistroFamily(); ok {
		t.Errorf("the servers shouldn't be tagged with a family, got %q", family)
	}
	if *dry != 1 {
		t.Errorf("the dry run ran %d times, want once", *dry)
	}
	if err := runInit(context.Background(), strings.NewReader(""), &out, path, initFlags{}, false); err == nil || !strings.Contains(err.Error(), "never overwrites") {
		t.Errorf("an existing file: %v", err)
	}
}

// A server that can't be reached is shown with its fix, and checked again once fixed; servers
// that all run one family get only that family's tasks.
func TestRunInitChecksServers(t *testing.T) {
	stubInit(t, func(call int, spec gorun.InitSpec) []gorun.DoctorReport {
		if call == 1 {
			return []gorun.DoctorReport{reachable("web1", "debian"), {Server: "web2", Address: "web2:22", Checks: []gorun.DoctorCheck{
				{Name: "connect", Status: gorun.DoctorFail, Detail: "connection refused", Fix: "is sshd running?"}}}}
		}
		return []gorun.DoctorReport{reachable("web1", "debian"), reachable("web2", "debian")}
	})
	path := filepath.Join(t.TempDir(), "prod", "Gorunfile") // its folder is made
	answers := strings.Join([]string{"Shop", "web1, web2", "deploy", "", "c", "", "n"}, "\n") + "\n"
	var out bytes.Buffer
	if err := runInit(context.Background(), strings.NewReader(answers), &out, path, initFlags{}, true); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, want := range []string{"✗ web2", "fix: is sshd running?", "1 of 2 failed", "✓ web1 (web1:22) Ubuntu 24.04 LTS", "They all run Ubuntu, Debian", "for Ubuntu, Debian:", "gorun web -f "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"debian"`) {
		t.Errorf("the servers aren't tagged debian:\n%s", data)
	}
}

func TestRunInitFlagsOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Gorunfile")
	f := initFlags{servers: "a=1.2.3.4", user: "root", distro: "arch", adds: []string{"chrony"}}
	if err := runInit(context.Background(), strings.NewReader(""), &bytes.Buffer{}, path, f, false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "[tasks.chrony]") || !strings.Contains(string(data), "pacman") {
		t.Errorf("no chrony task in\n%s", data)
	}
	if err := runInit(context.Background(), strings.NewReader(""), &bytes.Buffer{}, path+"2", initFlags{}, false); err == nil {
		t.Error("no servers and no terminal was accepted")
	}
}

func TestRunAddAndLintOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Gorunfile")
	if err := os.WriteFile(path, []byte("[servers.hosts.a]\nhostname = \"a\"\n[servers.hosts.a.ssh]\nusername = \"u\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var cfg gorun.Config
	if err := cfg.LoadFile(path); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runAdd(nil, &out, &cfg, []string{"firewall-port:port=8080"}, "rocky"); err != nil || !strings.Contains(out.String(), "allow-8080") || !strings.Contains(out.String(), "RHEL") {
		t.Fatalf("runAdd = %v, %q", err, out.String())
	}
	var again gorun.Config
	if err := again.LoadFile(path); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	printFindings(&out, again.Lint())
	if !strings.Contains(again.Tasks["allow-8080"].Cmd, "firewall-cmd") {
		t.Errorf("not the firewalld task: %q", again.Tasks["allow-8080"].Cmd)
	}
	if err := runAdd(nil, &out, &again, []string{"firewall-port:port=9090"}, "alpine"); err == nil || !strings.Contains(err.Error(), "no tasks for Alpine") {
		t.Errorf("firewall-port on Alpine: %v", err)
	}
	if !strings.Contains(out.String(), "allow-8080") || !strings.Contains(out.String(), "never runs") {
		t.Errorf("lint output = %q", out.String())
	}
	if nodes := lintTreeNodes(again.Lint()); len(nodes) == 0 || len(nodes[0].children) == 0 {
		t.Errorf("tree = %+v", nodes)
	}
}

// In a terminal, gorun add asks for what an entry needs, then shows the task it wrote.
func TestRunAddAsks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Gorunfile")
	if err := os.WriteFile(path, []byte("[servers.hosts.a]\nhostname = \"a\"\ndistro = \"ubuntu\"\n[servers.hosts.a.ssh]\nusername = \"u\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var cfg gorun.Config
	if err := cfg.LoadFile(path); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runAdd(strings.NewReader("\njq\n"), &out, &cfg, []string{"package"}, ""); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"such as nginx", "[tasks.jq]\n", "apt-get install -y jq", "ordinary task", "gorun check jq"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	// its only server runs Ubuntu, so the other distributions are left out
	if strings.Contains(out.String(), "pacman") {
		t.Errorf("wrote Arch's part too:\n%s", out.String())
	}
	if err := runAdd(nil, &out, &cfg, []string{"package"}, ""); err == nil || !strings.Contains(err.Error(), "needs pkg") {
		t.Errorf("no value and no terminal: %v", err)
	}
}

func TestDoctorAndCatalogViews(t *testing.T) {
	reports := []gorun.DoctorReport{
		{Server: "web1", Address: "10.0.0.5:22", Checks: []gorun.DoctorCheck{
			{Name: "connect", Status: gorun.DoctorOK, Detail: "in 5ms"},
			{Name: "sudo", Status: gorun.DoctorFail, Detail: "asks for a password", Fix: "give it passwordless sudo"},
		}},
	}
	var out bytes.Buffer
	printDoctor(&out, reports)
	for _, want := range []string{"web1 (10.0.0.5:22)", "fail sudo", "fix: give it passwordless sudo", "1 failing"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("doctor output lacks %q:\n%s", want, out.String())
		}
	}
	nodes := doctorTreeNodes(reports)
	if len(nodes) != 1 || !strings.Contains(nodes[0].detail, "FAILING") || len(nodes[0].children[1].children) != 1 {
		t.Errorf("doctor tree = %+v", nodes)
	}
	out.Reset()
	alpine, _ := catalogList("alpine")
	printCatalog(&out, alpine)
	if !strings.Contains(out.String(), "docker") || strings.Contains(out.String(), "firewall-port") || len(catalogTreeNodes(alpine)) != len(alpine) {
		t.Errorf("catalog output = %q", out.String())
	}
}

// A file full of tasks with no check doesn't fill the doctor's output with their names.
func TestShortFindingNamesAFewTasks(t *testing.T) {
	f := gorun.Finding{Message: "no check", Tasks: strings.Split("a b c d e f g h i j", " ")}
	if got := shortFinding(f); !strings.HasPrefix(got, "no check: a, b, c, d, e, f, g, h and 2 more") {
		t.Errorf("got %q", got)
	}
	f.Tasks = f.Tasks[:8]
	if got := shortFinding(f); got != "no check: a, b, c, d, e, f, g, h" {
		t.Errorf("got %q", got)
	}
}

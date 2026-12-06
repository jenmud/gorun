package main

import (
	"bytes"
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
	for _, bad := range []string{"nope", "package:pkg", "package:=x"} {
		if _, err := parseAdd(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// The wizard asks for what the flags left out, and writes a Gorunfile that loads.
func TestRunInitWizard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Gorunfile")
	answers := strings.Join([]string{
		"Shop",                // title
		"web1=10.0.0.5, web2", // servers
		"deploy",              // user
		"",                    // key
		"1 9",                 // catalog picks: auto-updates and service
		"", "", "",            // defaults of service's params
		"",
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := runInit(strings.NewReader(answers), &out, path, initFlags{}, true); err != nil {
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
	if err := runInit(strings.NewReader(""), &out, path, initFlags{}, false); err == nil || !strings.Contains(err.Error(), "never overwrites") {
		t.Errorf("an existing file: %v", err)
	}
}

func TestRunInitFlagsOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Gorunfile")
	f := initFlags{servers: "a=1.2.3.4", user: "root", distro: "arch", adds: []string{"chrony"}}
	if err := runInit(strings.NewReader(""), &bytes.Buffer{}, path, f, false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "[tasks.chrony]") || !strings.Contains(string(data), "pacman") {
		t.Errorf("no chrony task in\n%s", data)
	}
	if err := runInit(strings.NewReader(""), &bytes.Buffer{}, path+"2", initFlags{}, false); err == nil {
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
	if err := runAdd(&out, &cfg, []string{"firewall-port:port=8080"}, "rocky"); err != nil || !strings.Contains(out.String(), "allow-8080") || !strings.Contains(out.String(), "RHEL") {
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
	if err := runAdd(&out, &again, []string{"firewall-port:port=9090"}, "alpine"); err == nil || !strings.Contains(err.Error(), "no tasks for Alpine") {
		t.Errorf("firewall-port on Alpine: %v", err)
	}
	if !strings.Contains(out.String(), "allow-8080") || !strings.Contains(out.String(), "never runs") {
		t.Errorf("lint output = %q", out.String())
	}
	if nodes := lintTreeNodes(again.Lint()); len(nodes) == 0 || len(nodes[0].children) == 0 {
		t.Errorf("tree = %+v", nodes)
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

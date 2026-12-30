package gorun

import (
	"context"
	"strings"
	"testing"
)

func TestCatalogMatch(t *testing.T) {
	for request, want := range map[string]string{
		"Install Docker on the web servers":           "docker",
		"install the fail2ban package":                "fail2ban",
		"open port 8080 in the firewall":              "firewall-port",
		"keep the clock in sync with ntp":             "chrony",
		"set the time zone to Europe/Prague":          "timezone",
		"alert me when the disk is nearly full":       "disk-alert",
		"turn on unattended-upgrades":                 "auto-updates",
		"install the jq package":                      "package",
		"install redis and keep it running":           "service",
		"write a task that prints the server facts":   "facts",
		"install docker and keep the service running": "docker",
		"deploy my app from git":                      "",
		"why did the last run fail?":                  "",
	} {
		e, ok := CatalogMatch(request)
		if got := e.ID; !ok && got != "" || got != want {
			t.Errorf("CatalogMatch(%q) = %q, want %q", request, got, want)
		}
	}
}

func TestCatalogExample(t *testing.T) {
	rocky := &Config{Servers: []Server{{Name: "db", Distro: "rocky"}}}
	mixed := &Config{Servers: []Server{{Name: "db", Distro: "rocky"}, {Name: "web", Distro: "ubuntu"}}}
	alpine := &Config{Servers: []Server{{Name: "edge", Distro: "alpine"}}}
	for _, tc := range []struct {
		name, request string
		cfg           *Config
		want, not     []string
	}{
		{"debian by default", "install docker", nil, []string{`"Install Docker Engine"`, "get.docker.com", "[tasks.docker]"}, []string{"dnf"}},
		{"the request's distribution", "install docker on rocky", nil, []string{"dnf install -y docker-ce"}, []string{"get.docker.com"}},
		{"the servers' distribution", "install docker", rocky, []string{"dnf install -y docker-ce"}, []string{"get.docker.com", "[tasks.docker.redhat]"}},
		{"a part per family", "install docker", mixed, []string{"[tasks.docker.debian]", "[tasks.docker.redhat]"}, nil},
		{"the port asked for", "open port 8080 in the firewall", nil, []string{"[tasks.allow-8080]", "ufw allow 8080/tcp", "port (the TCP port to allow, here 8080)"}, []string{"443"}},
		{"the package asked for", "install the jq package", rocky, []string{"[tasks.jq]", "dnf install -y jq", "rpm -q jq"}, []string{"htop"}},
		{"a service named after its package", "install redis and keep it running", nil, []string{"[tasks.redis-install]", "[tasks.redis]", "systemctl enable --now redis"}, []string{"nginx"}},
		{"a time zone", "set the timezone to Europe/Prague", nil, []string{"set-timezone Europe/Prague"}, []string{"set-timezone UTC"}},
		{"two numbers keep the default", "open ports 80 and 443 in the firewall", nil, []string{"[tasks.allow-443]"}, nil},
	} {
		got := CatalogExample(tc.request, tc.cfg)
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: CatalogExample(%q) lacks %q:\n%s", tc.name, tc.request, w, got)
			}
		}
		for _, n := range tc.not {
			if strings.Contains(got, n) {
				t.Errorf("%s: CatalogExample(%q) has %q:\n%s", tc.name, tc.request, n, got)
			}
		}
	}
	if got := CatalogExample("open port 8080 in the firewall", alpine); got != "" {
		t.Errorf("an entry with no tasks for the servers' family is shown:\n%s", got)
	}
	has := &Config{Tasks: map[string]Task{"docker": {Description: "Install Docker"}}}
	if got := CatalogExample("install docker", has); got != "" {
		t.Errorf("an entry whose tasks the Gorunfile has is shown:\n%s", got)
	}
	if got := CatalogExample("deploy my app", nil); got != "" {
		t.Errorf("no entry fits, yet:\n%s", got)
	}
}

// The example's tasks are what ExtractTasks takes, so a model that copies them succeeds.
func TestCatalogExampleTasksLoad(t *testing.T) {
	for _, e := range Catalog() {
		for _, k := range e.Keywords {
			got := CatalogExample("please "+k, nil)
			if got == "" {
				continue
			}
			text := got[strings.Index(got, "\n[tasks.")+1:]
			if _, err := ExtractTasks(text, nil); err != nil {
				t.Errorf("%s (%q): %v\n%s", e.ID, k, err, text)
			}
		}
		if len(e.Keywords) == 0 {
			continue // not an example for the assistant; see CatalogEntry.Keywords
		}

	}
}

func TestGenerateTasksShowsACatalogEntry(t *testing.T) {
	srv, got := fakeModel(t, "[tasks.docker]\ndescription = \"d\"\ncmd = \"true\"\ncheck = \"false\"\nverify = \"true\"\n")
	if _, err := (Assistant{URL: srv.URL + "/v1"}).GenerateTasks(context.Background(), "install docker", nil); err != nil {
		t.Fatal(err)
	}
	if system := (*got)[0][0].Content; !strings.Contains(system, "tested entry for this request") || !strings.Contains(system, "get.docker.com") {
		t.Errorf("system prompt has no catalog example:\n%s", system)
	}
}

package gorun

import (
	"strings"
	"testing"
)

func TestParseInitServers(t *testing.T) {
	got, err := ParseInitServers("web1=10.0.0.5, 10.0.0.6:2222\ndb.example.com")
	if err != nil {
		t.Fatal(err)
	}
	want := []InitServer{{"web1", "10.0.0.5", 0}, {"10-0-0-6", "10.0.0.6", 2222}, {"db-example-com", "db.example.com", 0}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("server %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	for _, bad := range []string{"a b=c;d", "host:99999", "x=1.2.3.4 x=1.2.3.5", "bad host!"} {
		if _, err := ParseInitServers(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// A new Gorunfile loads, runs the chosen tasks on every server over SSH, and lints clean.
func TestInitSpecGorunfileLoads(t *testing.T) {
	servers, _ := ParseInitServers("web1=10.0.0.5, web2=10.0.0.6:2222")
	spec := InitSpec{
		Title: `Shop "prod"`, User: "deploy", Servers: servers,
		Entries: []InitEntry{
			{ID: "service", Params: map[string]string{"pkg": "nginx", "svc": "nginx", "name": "nginx"}},
			{ID: "fail2ban"},
		},
	}
	text, err := spec.Gorunfile()
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := cfg.Load(strings.NewReader(text)); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	pipes, err := cfg.ServersPipeline()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web1", "web2"} {
		var tasks []string
		for _, task := range pipes[name].Tasks {
			tasks = append(tasks, task.Name)
		}
		if got := strings.Join(tasks, " "); !strings.Contains(got, "nginx-install") || !strings.Contains(got, "fail2ban") {
			t.Errorf("%s runs %q", name, got)
		}
		if pipes[name].IsLocal() {
			t.Errorf("%s would run on this machine, not over SSH", name)
		}
	}
	if cfg.Title != `Shop "prod"` || cfg.Servers[1].SSH.Port != 2222 {
		t.Errorf("title %q, ports %+v", cfg.Title, cfg.Servers)
	}
	for _, f := range cfg.Lint() {
		if f.Severity != SeverityInfo {
			t.Errorf("a new Gorunfile lints with %s", f)
		}
	}
}

func TestInitSpecRejectsMistakes(t *testing.T) {
	servers, _ := ParseInitServers("a=1.2.3.4")
	for name, spec := range map[string]InitSpec{
		"no servers":      {},
		"bad user":        {Servers: servers, User: "root; reboot"},
		"unknown entry":   {Servers: servers, Entries: []InitEntry{{ID: "nope"}}},
		"bad value":       {Servers: servers, Entries: []InitEntry{{ID: "apt-package", Params: map[string]string{"pkg": "x;y"}}}},
		"same task twice": {Servers: servers, Entries: []InitEntry{{ID: "chrony"}, {ID: "chrony"}}},
	} {
		if _, err := spec.Gorunfile(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// An Alpine Gorunfile gets the Alpine tasks: apk and OpenRC.
func TestInitSpecForAlpine(t *testing.T) {
	servers, _ := ParseInitServers("box=10.0.0.9")
	text, err := InitSpec{Distro: "alpine", User: "root", Servers: servers, Entries: []InitEntry{{ID: "service", Params: map[string]string{"pkg": "nginx"}}}}.Gorunfile()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"apk add --no-cache nginx", "rc-update add nginx default", `tags = ["linux", "alpine"]`} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

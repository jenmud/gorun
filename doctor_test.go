package gorun

import (
	"context"
	"strings"
	"testing"
)

// A local server is checked with this machine's own shell.
func TestDoctorLocalServer(t *testing.T) {
	var cfg Config
	if err := cfg.Load(strings.NewReader("[servers]\ntasks=[\"t\"]\n[servers.hosts.here]\n[tasks.t]\ncmd=\"true\"\nlocal=true\n")); err != nil {
		t.Fatal(err)
	}
	var got []string
	reports := cfg.Doctor(context.Background(), cfg.Servers, func(r DoctorReport) { got = append(got, r.Server) })
	if len(reports) != 1 || len(got) != 1 || got[0] != "here" {
		t.Fatalf("reports %+v, callbacks %v", reports, got)
	}
	names := map[string]DoctorStatus{}
	for _, c := range reports[0].Checks {
		names[c.Name] = c.Status
	}
	for _, name := range []string{"connect", "user", "system", "sudo", "disk", "clock"} {
		if _, ok := names[name]; !ok {
			t.Errorf("no %s check in %+v", name, reports[0].Checks)
		}
	}
	if names["clock"] != DoctorOK {
		t.Errorf("checks = %v", names)
	}
}

// A server nobody answers for fails at connect, with what to try.
func TestDoctorUnreachableServer(t *testing.T) {
	s := Server{Name: "gone", Hostname: "127.0.0.1", SSH: SSH{User: "u", Port: 1}}
	var cfg Config
	r := cfg.Doctor(context.Background(), []Server{s}, nil)[0]
	if !r.Failed() || len(r.Checks) != 1 || r.Checks[0].Name != "connect" || r.Checks[0].Fix == "" {
		t.Fatalf("report = %+v", r)
	}
	if !strings.Contains(r.Checks[0].Fix, "Nothing is listening on 127.0.0.1:1") {
		t.Errorf("fix = %q", r.Checks[0].Fix)
	}
}

// A distro that names another family than the server runs is warned about: a run would use the
// wrong part.
func TestDoctorWarnsWhenDistroDisagrees(t *testing.T) {
	var probe Config
	if err := probe.Load(strings.NewReader("[servers.hosts.here]\n")); err != nil {
		t.Fatal(err)
	}
	mine := probe.Doctor(context.Background(), probe.Servers, nil)[0].Family
	if mine == "" {
		t.Skip("this machine's distribution isn't one the library knows")
	}
	other := FamilyAlpine
	if mine == FamilyAlpine {
		other = FamilyDebian
	}
	var cfg Config
	if err := cfg.Load(strings.NewReader("[servers.hosts.here]\ndistro = \"" + other + "\"\n")); err != nil {
		t.Fatal(err)
	}
	r := cfg.Doctor(context.Background(), cfg.Servers, nil)[0]
	if r.Family != other {
		t.Errorf("family = %q, want %q: a run goes by distro", r.Family, other)
	}
	for _, c := range r.Checks {
		if c.Name == "distro" && c.Status == DoctorWarn && strings.Contains(c.Detail, "distro = \""+other+"\"") {
			return
		}
	}
	t.Errorf("no distro warning in %+v", r.Checks)
}

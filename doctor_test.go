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

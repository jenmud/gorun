package websrv

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/store"
)

func TestOSFromRecord(t *testing.T) {
	for name, want := range map[string]string{
		"Ubuntu 24.04.1 LTS":                  gorun.FamilyDebian,
		"Red Hat Enterprise Linux 9.4 (Plow)": gorun.FamilyRedHat,
		"Debian GNU/Linux 12 (bookworm)":      gorun.FamilyDebian,
		"Alpine Linux v3.20":                  gorun.FamilyAlpine,
		"openSUSE Leap 15.6":                  "",
	} {
		if got := osFromRecord(name, "").Family; got != want {
			t.Errorf("osFromRecord(%q) family = %q, want %q", name, got, want)
		}
	}
	if got := osFromRecord("Something 1", gorun.FamilyArch).Family; got != gorun.FamilyArch {
		t.Errorf("the part that ran doesn't name the family: %q", got)
	}
}

// The assistant is told what each server runs: what a run read from it, or gorun doctor, and
// the shared Gorunfile is left as it was.
func TestChatContextNamesEachServersDistribution(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	ctx := context.Background()
	st, now := a.store, time.Now()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.CreateRun(ctx, "run-1", "setup", "box", 1, now))
	must(st.AddServer(ctx, "run-1", "local-1", "local"))
	must(st.UpsertTask(ctx, "run-1", "local-1", "hello", store.StateDone, "echo hi", "hi", "", 0, time.Millisecond))
	must(st.SetTaskOS(ctx, "run-1", "local-1", "hello", nil, nil, "Rocky Linux 9.4 (Blue Onyx)", ""))
	must(st.FinishRun(ctx, "run-1", true, 1, 0, 0, time.Second, now.Add(time.Second)))

	cfg := a.withDistros(ctx, a.cfg, nil)
	got := a.chatContext(ctx, cfg, "", "")
	for _, want := range []string{"- local-1 at local, runs on this machine, distribution Rocky Linux 9.4 (Blue Onyx) (family redhat)", "all run RHEL, Rocky, Alma, Fedora"} {
		if !strings.Contains(got, want) {
			t.Errorf("context lacks %q:\n%s", want, got)
		}
	}
	if a.cfg.Servers[0].OS.Family != "" {
		t.Error("withDistros changed the loaded Gorunfile's servers")
	}

	// with no run that read it, gorun doctor's family is used
	b, _ := newTestApp(t)
	t.Cleanup(b.stopScheduler)
	b.noteDoctorDistros(ctx, []gorun.DoctorReport{{Server: "local-1", Family: gorun.FamilyAlpine}})
	if got := b.chatContext(ctx, b.withDistros(ctx, b.cfg, nil), "", ""); !strings.Contains(got, "distribution family alpine (Alpine)") {
		t.Errorf("context lacks doctor's family:\n%s", got)
	}
}

// A server nothing else places is read before the assistant writes tasks, once, and what was
// read is kept in the history database for the next start.
func TestWithDistrosReadsUnknownServersAndKeepsThem(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	ctx := context.Background()
	calls := 0
	a.probeOS = func(_ context.Context, s gorun.Server) (gorun.OS, error) {
		calls++
		return gorun.OS{ID: "rocky", Version: "9.4", Name: "Rocky Linux 9.4 (Blue Onyx)", Family: gorun.FamilyRedHat}, nil
	}
	var said []string
	cfg := a.withDistros(ctx, a.cfg, func(s string) { said = append(said, s) })
	if got := gorun.DistroNote(cfg); !strings.Contains(got, "all run RHEL, Rocky, Alma, Fedora") {
		t.Errorf("the read distribution doesn't reach the assistant: %q", got)
	}
	if len(said) != 1 || !strings.Contains(said[0], "local-1") {
		t.Errorf("status = %q", said)
	}
	if distroNotice(cfg) != "" {
		t.Errorf("notice for a known server: %q", distroNotice(cfg))
	}
	a.withDistros(ctx, a.cfg, nil)
	if calls != 1 {
		t.Errorf("read the server %d times, want once", calls)
	}

	// a restart keeps it
	b := &app{store: a.store}
	b.probeOS = func(context.Context, gorun.Server) (gorun.OS, error) {
		t.Error("read a server whose distribution was kept")
		return gorun.OS{}, errors.New("no")
	}
	if got := gorun.DistroNote(b.withDistros(ctx, a.cfg, nil)); !strings.Contains(got, "RHEL, Rocky") {
		t.Errorf("not kept over a restart: %q", got)
	}
}

// A server that can't be read is named to the person, the model is told, and it isn't tried
// again straight away.
func TestWithDistrosNamesServersItCantRead(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	ctx := context.Background()
	calls := 0
	a.probeOS = func(context.Context, gorun.Server) (gorun.OS, error) {
		calls++
		return gorun.OS{}, errors.New("connection refused")
	}
	cfg := a.withDistros(ctx, a.cfg, nil)
	if got := distroNotice(cfg); !strings.Contains(got, "local-1 runs") || !strings.Contains(got, "Ubuntu or Debian") {
		t.Errorf("notice = %q", got)
	}
	if got := gorun.DistroNote(cfg); !strings.Contains(got, "can't tell which distribution local-1 runs") {
		t.Errorf("note = %q", got)
	}
	a.withDistros(ctx, a.cfg, nil)
	if calls != 1 {
		t.Errorf("tried %d times, want once until probeRetry passes", calls)
	}
}

// A distribution kept for a server at one address isn't used once it moves to another.
func TestRememberedDistroGoesByAddress(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	ctx := context.Background()
	a.noteDoctorDistros(ctx, []gorun.DoctorReport{{Server: "web", Address: "10.0.0.5:22", OS: gorun.OS{ID: "alpine", Family: gorun.FamilyAlpine}}})
	if _, ok := a.rememberedDistro(ctx, gorun.Server{Name: "web", Hostname: "10.0.0.6", SSH: gorun.SSH{User: "x", Port: 22}}); ok {
		t.Error("used a distribution read at another address")
	}
}

func TestSetupKeepsTheDistribution(t *testing.T) {
	a, path := newTestApp(t)
	rec := post(t, a, "/setup/server", url.Values{"address": {"10.0.0.5"}, "user": {"deploy"}, "distro": {"rocky"}})
	if loc := rec.Header().Get("Location"); rec.Code != 303 || strings.Contains(loc, "bad=1") {
		t.Fatalf("add: %d %s", rec.Code, loc)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), `distro = "rocky"`) {
		t.Errorf("the distro wasn't written:\n%s", data)
	}
	if rec := post(t, a, "/setup/server", url.Values{"address": {"10.0.0.6"}, "distro": {"plan9"}}); rec.Code != 422 {
		t.Errorf("an unknown distro: %d", rec.Code)
	}

	// the check's distribution, confirmed afterwards
	post(t, a, "/setup/server", url.Values{"address": {"10.0.0.7"}, "user": {"deploy"}})
	rec = post(t, a, "/setup/distro", url.Values{"server": {"10-0-0-7"}, "distro": {"ubuntu"}})
	if loc := rec.Header().Get("Location"); rec.Code != 303 || strings.Contains(loc, "bad=1") {
		t.Fatalf("keep: %d %s", rec.Code, loc)
	}
	data, _ := os.ReadFile(path)
	if i := strings.Index(string(data), "[servers.hosts.10-0-0-7]"); i < 0 || !strings.Contains(string(data[i:]), `distro = "ubuntu"`) || !strings.Contains(string(data[i:]), `username = "deploy"`) {
		t.Errorf("the kept distro or the server's settings are wrong:\n%s", data)
	}
}

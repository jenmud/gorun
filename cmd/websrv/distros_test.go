package websrv

import (
	"context"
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

	cfg := a.withDistros(ctx, a.cfg)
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
	b.noteDoctorDistros([]gorun.DoctorReport{{Server: "local-1", Family: gorun.FamilyAlpine}})
	if got := b.chatContext(ctx, b.withDistros(ctx, b.cfg), "", ""); !strings.Contains(got, "distribution family alpine (Alpine)") {
		t.Errorf("context lacks doctor's family:\n%s", got)
	}
}

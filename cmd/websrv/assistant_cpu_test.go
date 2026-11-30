package websrv

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

// The Assistant page's CPU switch is kept in the database and read back; GORUN_LLM_CPU always
// keeps the model on the CPU and can't be switched off from the page.
func TestCPUSwitchIsKeptAndEnvWins(t *testing.T) {
	t.Setenv("GORUN_LLM_CPU", "")
	a, st := newStoredApp(t)
	ctx := context.Background()

	if on, _, _ := a.cpuState(ctx); on {
		t.Fatal("the switch starts off")
	}
	if msg := flashOfRec(t, postForm(t, a, "/assistant/cpu", url.Values{"on": {"on"}})); !strings.Contains(msg, "runs on the CPU") {
		t.Fatalf("switch on = %q", msg)
	}
	if v, _, _ := st.Setting(ctx, cpuSetting); v != "on" {
		t.Errorf("saved setting = %q, want on", v)
	}
	if on, reason, fromEnv := a.cpuState(ctx); !on || fromEnv || reason == "" {
		t.Errorf("cpuState = %v %q %v after switching on", on, reason, fromEnv)
	}

	postForm(t, a, "/assistant/cpu", url.Values{"on": {"off"}})
	if on, _, _ := a.cpuState(ctx); on {
		t.Error("switching off didn't take")
	}

	t.Setenv("GORUN_LLM_CPU", "1")
	if on, reason, fromEnv := a.cpuState(ctx); !on || !fromEnv || reason != "GORUN_LLM_CPU is set" {
		t.Errorf("with GORUN_LLM_CPU, cpuState = %v %q %v", on, reason, fromEnv)
	}
	if msg := flashOfRec(t, postForm(t, a, "/assistant/cpu", url.Values{"on": {"off"}})); !strings.Contains(msg, "stays on the CPU") {
		t.Errorf("switch off with the env set = %q", msg)
	}
}

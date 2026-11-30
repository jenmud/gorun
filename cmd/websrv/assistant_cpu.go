package websrv

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/envvars"
)

// cpuSetting is the settings row an admin turns the built-in model's CPU-only switch on with.
const cpuSetting = "assistant_cpu"

// cpuState says whether the built-in model must run on the CPU, and why. GORUN_LLM_CPU always
// wins: it can't be switched off on the page. Otherwise the Assistant page's switch decides.
func (a *app) cpuState(ctx context.Context) (on bool, reason string, fromEnv bool) {
	if envvars.Bool("GORUN_LLM_CPU") {
		return true, "GORUN_LLM_CPU is set", true
	}
	if a.store == nil {
		return false, "", false
	}
	v, _, err := a.store.Setting(ctx, cpuSetting)
	if err != nil {
		slog.ErrorContext(ctx, "read the CPU setting", "error", err)
	}
	if v == "on" {
		return true, "turned on for the assistant on the Assistant page", false
	}
	return false, "", false
}

// newGen makes the assistant's generator for p, with the built-in model on the CPU when the
// CPU-only switch is on.
func (a *app) newGen(p provider) *generator {
	g := newGenerator(p)
	if g.engine != nil {
		_, reason, _ := a.cpuState(context.Background())
		g.engine.SetCPU(reason)
	}
	return g
}

// cpuData is the Assistant page's CPU switch, shown when the built-in model is in use.
func (a *app) cpuData(ctx context.Context) ui.CPUData {
	on, _, fromEnv := a.cpuState(ctx)
	return ui.CPUData{On: on, FromEnv: fromEnv, CanSave: a.store != nil}
}

// cpuHandler turns the built-in model's CPU-only switch on or off. It takes effect on the next
// question, as the model is reloaded the new way.
func (a *app) cpuHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if _, _, fromEnv := a.cpuState(ctx); fromEnv {
		redirectWith(w, r, "/assistant", "GORUN_LLM_CPU is set, so the model stays on the CPU. Unset it to choose here.", true)
		return
	}
	if a.store == nil {
		redirectWith(w, r, "/assistant", "The history database isn't open, so the switch can't be kept.", true)
		return
	}
	on := r.PostFormValue("on") == "on"
	value := "off"
	if on {
		value = "on"
	}
	if err := a.store.SetSetting(ctx, cpuSetting, value); err != nil {
		redirectWith(w, r, "/assistant", "Couldn't save it: "+err.Error(), true)
		return
	}
	if g := a.gen(); g != nil && g.engine != nil {
		_, reason, _ := a.cpuState(ctx)
		g.engine.SetCPU(reason)
	}
	slog.InfoContext(ctx, "assistant CPU only", "on", on, "by", signedIn(r))
	if on {
		redirectWith(w, r, "/assistant", "The assistant's model runs on the CPU from its next answer. It is slower than a GPU, but works where the GPU is virtual or software.", false)
		return
	}
	redirectWith(w, r, "/assistant", "The assistant's model uses the GPU again when one is found, from its next answer.", false)
}

package websrv

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/envvars"
)

// providerSetting is the settings row that keeps the provider an admin picked on the Assistant
// page. When it is set, it wins over GORUN_LLM_URL, GORUN_LLM_MODEL and GORUN_LLM_API_KEY.
// It holds the API key, so it is only read and written encrypted.
const providerSetting = "assistant_provider"

// Provider kinds.
const (
	providerBuiltin = "builtin" // gorun's own model, in-process
	providerClaude  = "claude"  // Anthropic's Messages API
	providerOpenAI  = "openai"  // an OpenAI-compatible chat API: OpenAI, Ollama, LM Studio, …
)

// openAIURL is the URL an OpenAI provider starts with.
const openAIURL = "https://api.openai.com/v1"

// provider is who answers the assistant: which kind, and where and how to ask it.
type provider struct {
	Kind   string `json:"kind"`
	URL    string `json:"url,omitempty"`
	Model  string `json:"model,omitempty"`
	APIKey string `json:"api_key,omitempty"`
	Saved  bool   `json:"-"` // picked on the page, rather than from gorun's environment
}

// envProvider is the provider gorun's environment names.
func envProvider() provider {
	p := provider{
		URL:    envvars.Get("GORUN_LLM_URL"),
		Model:  envvars.Get("GORUN_LLM_MODEL"),
		APIKey: envvars.Get("GORUN_LLM_API_KEY"),
	}
	switch {
	case p.URL == "":
		p.Kind = providerBuiltin
	case gorun.IsClaudeURL(p.URL):
		p.Kind = providerClaude
	default:
		p.Kind = providerOpenAI
	}
	return p
}

// check says what a provider still needs before it can answer.
func (p provider) check() error {
	switch p.Kind {
	case providerBuiltin, providerClaude:
		return nil
	case providerOpenAI:
		if p.URL == "" {
			return fmt.Errorf("an OpenAI-compatible provider needs its API's URL, such as %s", openAIURL)
		}
		if !strings.HasPrefix(p.URL, "http://") && !strings.HasPrefix(p.URL, "https://") {
			return fmt.Errorf("the URL must start with http:// or https://")
		}
		if p.Model == "" {
			return fmt.Errorf("an OpenAI-compatible provider needs the model's name, as that API lists it")
		}
		return nil
	}
	return fmt.Errorf("unknown provider %q", p.Kind)
}

// gen is the assistant's current generator.
func (a *app) gen() *generator { return a.genp.Load() }

// savedProvider is the provider kept in the history database, if an admin picked one.
func (a *app) savedProvider(ctx context.Context) (provider, bool) {
	if a.store == nil {
		return provider{}, false
	}
	v, ok, err := a.store.SecretSetting(ctx, providerSetting)
	if err != nil || !ok || v == "" {
		if err != nil {
			slog.WarnContext(ctx, "read the assistant's provider", "error", err)
		}
		return provider{}, false
	}
	var p provider
	if err := json.Unmarshal([]byte(v), &p); err != nil || p.check() != nil {
		slog.WarnContext(ctx, "the saved assistant provider is unusable; using gorun's environment", "error", cmp.Or(err, p.check()))
		return provider{}, false
	}
	p.Saved = true
	return p, true
}

// startProvider is the provider gorun starts with: the one saved on the page, else the
// environment's.
func (a *app) startProvider(ctx context.Context) provider {
	if p, ok := a.savedProvider(ctx); ok {
		return p
	}
	return envProvider()
}

// useProvider switches the assistant to p. A chat already running finishes with the model it
// started with; the built-in model it leaves is closed to free its memory.
func (a *app) useProvider(p provider) {
	old := a.genp.Swap(a.newGen(p))
	if old != nil && old.engine != nil {
		go old.close()
	}
}

// providerHandler saves the provider picked on the Assistant page and switches to it, or with
// reset=1, forgets it and goes back to gorun's environment.
func (a *app) providerHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/assistant", "Could not read the form.", true)
		return
	}
	ctx := r.Context()
	if r.PostFormValue("reset") == "1" {
		if a.store != nil {
			if err := a.store.SetSecretSetting(ctx, providerSetting, ""); err != nil {
				redirectWith(w, r, "/assistant", "Couldn't forget it: "+err.Error(), true)
				return
			}
		}
		p := envProvider()
		a.useProvider(p)
		slog.InfoContext(ctx, "assistant provider", "kind", p.Kind, "from", "environment", "by", signedIn(r))
		redirectWith(w, r, "/assistant", "The assistant uses gorun's environment settings again: "+a.gen().describe()+".", false)
		return
	}

	p := provider{
		Kind:  r.PostFormValue("kind"),
		URL:   strings.TrimSpace(r.PostFormValue("url")),
		Model: strings.TrimSpace(r.PostFormValue("model")),
	}
	key := strings.TrimSpace(r.PostFormValue("api_key"))
	var cur provider
	if g := a.gen(); g != nil {
		cur = g.provider
	}
	switch p.Kind {
	case providerBuiltin:
		p.URL, key = "", ""
	case providerClaude:
		p.URL = "https://api.anthropic.com"
		p.Model = cmp.Or(p.Model, gorun.DefaultClaudeModel)
	case providerOpenAI:
		p.URL = strings.TrimSuffix(cmp.Or(p.URL, openAIURL), "/")
	}
	// the key is never shown again, so an empty field keeps the one this provider already has
	if key == "" && cur.Kind == p.Kind {
		key = cur.APIKey
	}
	p.APIKey = key
	if err := p.check(); err != nil {
		redirectWith(w, r, "/assistant", err.Error(), true)
		return
	}
	saved := " It's used until gorun stops: the history database isn't open, so it can't be kept."
	if a.store != nil {
		b, _ := json.Marshal(p)
		if err := a.store.SetSecretSetting(ctx, providerSetting, string(b)); err != nil {
			redirectWith(w, r, "/assistant", "Couldn't save it: "+err.Error(), true)
			return
		}
		saved = " It's kept, and used again after a restart."
	}
	p.Saved = true
	a.useProvider(p)
	slog.InfoContext(ctx, "assistant provider", "kind", p.Kind, "url", p.URL, "model", p.Model, "by", signedIn(r))
	redirectWith(w, r, "/assistant", "The assistant now uses "+a.gen().describe()+"."+saved, false)
}

// providerData is the Assistant page's provider form, for an admin. The API key is never sent
// back to the page.
func (a *app) providerData() ui.ProviderData {
	var p provider
	if g := a.gen(); g != nil {
		p = g.provider
	}
	d := ui.ProviderData{Kind: p.Kind, URL: p.URL, Model: p.Model, HasKey: p.APIKey != "", Saved: p.Saved, CanSave: a.store != nil}
	if p.Kind == providerClaude && p.APIKey == "" && envvars.Get("ANTHROPIC_API_KEY") != "" {
		d.HasKey, d.KeyFromEnv = true, true
	}
	return d
}

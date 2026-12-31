package websrv

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/jenmud/gorun"
)

// An admin switches the assistant to Claude or an OpenAI-compatible API on the page, the choice
// survives a restart, the key never reaches the page, and Use gorun's environment settings
// forgets it.
func TestProviderSwitchesAndIsKept(t *testing.T) {
	t.Setenv("GORUN_LLM_URL", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	a, _ := newTestApp(t)
	ctx := context.Background()
	a.genp.Store(newGenerator(a.startProvider(ctx)))
	if k := a.gen().provider.Kind; k != providerBuiltin {
		t.Fatalf("starts with %q", k)
	}

	rec := post(t, a, "/assistant/provider", url.Values{"kind": {"claude"}, "api_key": {"sk-ant-secret"}})
	if rec.Code != 303 {
		t.Fatalf("save = %d", rec.Code)
	}
	g := a.gen()
	if _, ok := g.assistant.Engine.(*gorun.ClaudeEngine); !ok || g.engine != nil || g.assistant.Model != gorun.DefaultClaudeModel {
		t.Fatalf("not switched to Claude: %+v", g.assistant)
	}
	if v, _, err := a.store.Setting(ctx, providerSetting); err != nil || strings.Contains(v, "sk-ant") || !strings.HasPrefix(v, "sealed:") {
		t.Errorf("the API key is kept as %q, %v", v, err)
	}
	// a restart reads it back
	if p := a.startProvider(ctx); p.Kind != providerClaude || p.APIKey != "sk-ant-secret" || !p.Saved {
		t.Fatalf("after a restart: %+v", p)
	}
	// saving again with an empty key keeps it, and the page never shows it
	post(t, a, "/assistant/provider", url.Values{"kind": {"claude"}, "model": {"claude-sonnet-5-5"}})
	if p := a.gen().provider; p.APIKey != "sk-ant-secret" || p.Model != "claude-sonnet-5-5" {
		t.Fatalf("kept: %+v", p)
	}
	if page := get(t, a, "/assistant").Body.String(); strings.Contains(page, "sk-ant-secret") {
		t.Fatal("the API key is on the page")
	}

	// an OpenAI-compatible API needs a model; the Claude key doesn't carry over
	if rec := post(t, a, "/assistant/provider", url.Values{"kind": {"openai"}}); !strings.Contains(rec.Header().Get("Location"), "model") {
		t.Errorf("no model accepted: %s", rec.Header().Get("Location"))
	}
	post(t, a, "/assistant/provider", url.Values{"kind": {"openai"}, "url": {"http://localhost:11434/v1/"}, "model": {"qwen3:4b-instruct"}})
	if p := a.gen().provider; p.Kind != providerOpenAI || p.URL != "http://localhost:11434/v1" || p.APIKey != "" {
		t.Fatalf("openai: %+v", p)
	}
	if !a.gen().private() {
		t.Error("a local Ollama is private")
	}

	post(t, a, "/assistant/provider", url.Values{"reset": {"1"}})
	if p := a.gen().provider; p.Kind != providerBuiltin || p.Saved {
		t.Fatalf("reset: %+v", p)
	}
	if p := a.startProvider(ctx); p.Saved {
		t.Fatalf("still saved after reset: %+v", p)
	}
}

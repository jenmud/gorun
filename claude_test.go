//go:build !js

package gorun

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIsClaudeURL(t *testing.T) {
	for u, want := range map[string]bool{
		"https://api.anthropic.com":    true,
		"https://api.anthropic.com/v1": true,
		"http://localhost:11434/v1":    false,
		"https://api.openai.com/v1":    false,
		"":                             false,
	} {
		if got := IsClaudeURL(u); got != want {
			t.Errorf("IsClaudeURL(%q) = %v", u, got)
		}
	}
}

// ClaudeEngine sends the system messages as the cached system prompt, the rest as turns, and
// streams the reply's text to the chat trace.
func TestClaudeEngineChat(t *testing.T) {
	var got map[string]any
	var beta string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		beta = r.Header.Get("anthropic-beta")
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range []string{
			`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":0}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Port 80 "}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"is taken."}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
			`{"type":"message_stop"}`,
		} {
			var typ struct{ Type string }
			_ = json.Unmarshal([]byte(ev), &typ)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ.Type, ev)
		}
	}))
	defer srv.Close()

	var pieces []string
	ctx := WithChatTrace(context.Background(), &ChatTrace{Token: func(p string) { pieces = append(pieces, p) }})
	e := &ClaudeEngine{APIKey: "test", baseURL: srv.URL}
	reply, err := e.Chat(ctx, []ChatMessage{
		{Role: "system", Content: "You answer questions about gorun."},
		{Role: "user", Content: "Why did nginx fail?"},
		{Role: "assistant", Content: "Which run?"},
		{Role: "user", Content: "The last one."},
	})
	if err != nil {
		t.Fatal(err)
	}
	if reply != "Port 80 is taken." || strings.Join(pieces, "|") != "Port 80 |is taken." {
		t.Errorf("reply %q, pieces %q", reply, pieces)
	}
	if got["model"] != DefaultClaudeModel || got["fallbacks"] != "default" || !strings.Contains(beta, "server-side-fallback") {
		t.Errorf("model %v, fallbacks %v, beta %q", got["model"], got["fallbacks"], beta)
	}
	sys, _ := json.Marshal(got["system"])
	if !strings.Contains(string(sys), "You answer questions about gorun.") || !strings.Contains(string(sys), "ephemeral") {
		t.Errorf("system %s", sys)
	}
	if msgs, _ := got["messages"].([]any); len(msgs) != 3 {
		t.Errorf("%d messages, want 3: %v", len(msgs), got["messages"])
	}
}

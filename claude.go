//go:build !js

package gorun

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/shared/constant"
)

// DefaultClaudeModel is the model a ClaudeEngine asks when none is named.
const DefaultClaudeModel = "claude-opus-5-5"

// IsClaudeURL reports whether a model server URL is Anthropic's API, which ClaudeEngine speaks
// instead of the OpenAI-compatible chat API.
func IsClaudeURL(u string) bool {
	p, err := url.Parse(u)
	return err == nil && p.Hostname() == "api.anthropic.com"
}

// ClaudeEngine asks Claude, through Anthropic's Messages API. The conversation, including the
// Gorunfile and run history gorun puts in it, is sent to Anthropic.
type ClaudeEngine struct {
	APIKey string // when empty, the SDK's own lookup: ANTHROPIC_API_KEY, then an `ant auth login` profile
	Model  string // DefaultClaudeModel when empty

	baseURL string // tests point it at a fake API
}

// Chat sends the conversation to Claude and returns its reply, passing each piece to the
// context's ChatTrace as it arrives.
func (c *ClaudeEngine) Chat(ctx context.Context, messages []ChatMessage) (string, error) {
	var opts []option.RequestOption
	if c.APIKey != "" {
		opts = append(opts, option.WithAPIKey(c.APIKey))
	}
	if c.baseURL != "" {
		opts = append(opts, option.WithBaseURL(c.baseURL))
	}
	client := anthropic.NewClient(opts...)

	var system []string
	var msgs []anthropic.BetaMessageParam
	for _, m := range messages {
		switch m.Role {
		case "system":
			system = append(system, m.Content)
		case "assistant":
			msgs = append(msgs, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{
				Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(m.Content)},
			}})
		default:
			msgs = append(msgs, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(m.Content)))
		}
	}
	model := cmp.Or(c.Model, DefaultClaudeModel)
	params := anthropic.BetaMessageNewParams{
		Model:     model,
		MaxTokens: 16000,
		Messages:  msgs,
		// a chat answers one question at a time: medium effort is enough, and quicker
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortMedium},
		// a declined request is answered by the model Anthropic picks for it, in the same call
		Fallbacks: anthropic.BetaFallbacksParamUnion{OfDefault: constant.ValueOf[constant.Default]()},
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
	if len(system) > 0 {
		// the prompt and the Gorunfile come first and repeat each turn, so they are cached
		params.System = []anthropic.BetaTextBlockParam{{
			Text:         strings.Join(system, "\n\n"),
			CacheControl: anthropic.NewBetaCacheControlEphemeralParam(),
		}}
	}

	trace := ChatTraceFrom(ctx)
	trace.Statusf("Asking %s at Anthropic", model)
	stream := client.Beta.Messages.NewStreaming(ctx, params)
	msg := anthropic.BetaMessage{}
	for stream.Next() {
		ev := stream.Current()
		if err := msg.Accumulate(ev); err != nil {
			return "", fmt.Errorf("read Claude's reply: %w", err)
		}
		if d, ok := ev.AsAny().(anthropic.BetaRawContentBlockDeltaEvent); ok {
			if t, ok := d.Delta.AsAny().(anthropic.BetaTextDelta); ok {
				trace.Piece(t.Text)
			}
		}
	}
	if err := stream.Err(); err != nil {
		return "", fmt.Errorf("ask %s: %w", model, err)
	}
	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return "", errors.New("claude declined to answer this")
	}
	var reply strings.Builder
	for _, b := range msg.Content {
		if t, ok := b.AsAny().(anthropic.BetaTextBlock); ok {
			reply.WriteString(t.Text)
		}
	}
	return reply.String(), nil
}

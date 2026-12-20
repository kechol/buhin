// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/kechol/buhin/internal/config"
)

type anthropicProvider struct {
	s    *config.AISettings
	opts []option.RequestOption
}

func newAnthropic(s *config.AISettings) *anthropicProvider {
	// Credentials come only from api_key_env: the SDK's own lookup
	// (ANTHROPIC_* variables, profiles) could bill another account.
	opts := []option.RequestOption{option.WithoutEnvironmentDefaults(), option.WithoutOpenTelemetry()}
	if s.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(s.BaseURL))
	}
	return &anthropicProvider{s: s, opts: opts}
}

// Complete asks for the answer as structured output: current models
// reject a forced tool call and sampling parameters (spec §8.6).
func (p *anthropicProvider) Complete(ctx context.Context, req Request) (Response, error) {
	key := p.s.APIKey()
	if key == "" {
		return Response{}, fmt.Errorf("the API key variable %s is not set", p.s.APIKeyEnv)
	}
	schema, err := schemaMap(req.Schema)
	if err != nil {
		return Response{}, err
	}
	client := anthropic.NewClient(append(slices.Clone(p.opts), option.WithAPIKey(key))...)
	msg, err := client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:        req.Model,
		MaxTokens:    int64(req.MaxTokens),
		System:       []anthropic.TextBlockParam{{Text: req.System}},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(userText(req)))},
		OutputConfig: anthropic.OutputConfigParam{Format: anthropic.JSONOutputFormatParam{Schema: schema}},
	})
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			return Response{}, fmt.Errorf("anthropic: status %d", apiErr.StatusCode)
		}
		return Response{}, fmt.Errorf("anthropic: %w", err)
	}
	switch msg.StopReason {
	case anthropic.StopReasonRefusal:
		return Response{}, errors.New("anthropic: the model declined the request")
	case anthropic.StopReasonMaxTokens:
		return Response{}, errors.New("anthropic: the answer was cut off at max_tokens")
	}
	var text strings.Builder
	for _, block := range msg.Content {
		if t, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(t.Text)
		}
	}
	return Response{
		JSON:         json.RawMessage(text.String()),
		InputTokens:  int(msg.Usage.InputTokens),
		OutputTokens: int(msg.Usage.OutputTokens),
	}, nil
}

// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/kechol/buhin/internal/config"
)

// openAIProvider speaks the chat completions API of OpenAI-compatible
// servers, with the schema as a JSON-schema response format (spec §8.6).
type openAIProvider struct {
	s      *config.AISettings
	client *http.Client
}

func newOpenAI(s *config.AISettings) *openAIProvider {
	return &openAIProvider{s: s, client: &http.Client{}}
}

type chatRequest struct {
	Model          string         `json:"model"`
	Messages       []chatMessage  `json:"messages"`
	MaxTokens      int            `json:"max_tokens"`
	Temperature    float64        `json:"temperature"`
	ResponseFormat responseFormat `json:"response_format"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type       string     `json:"type"`
	JSONSchema jsonSchema `json:"json_schema"`
}

type jsonSchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
			Refusal string `json:"refusal"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

func (p *openAIProvider) Complete(ctx context.Context, req Request) (Response, error) {
	body, err := json.Marshal(chatRequest{
		Model: req.Model,
		Messages: []chatMessage{
			{Role: "system", Content: req.System},
			{Role: "user", Content: userText(req)},
		},
		MaxTokens:      req.MaxTokens,
		Temperature:    0, // spec §8.2: temperature 0 where the provider accepts one
		ResponseFormat: responseFormat{Type: "json_schema", JSONSchema: jsonSchema{Name: "answer", Strict: true, Schema: req.Schema}},
	})
	if err != nil {
		return Response{}, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(p.s.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	if key := p.s.APIKey(); key != "" {
		hr.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := p.client.Do(hr)
	if err != nil {
		return Response{}, fmt.Errorf("openai-compatible: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Response{}, fmt.Errorf("openai-compatible: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("openai-compatible: status %d", resp.StatusCode)
	}
	var cr chatResponse
	if err := json.Unmarshal(data, &cr); err != nil || len(cr.Choices) == 0 {
		return Response{}, errors.New("openai-compatible: malformed response")
	}
	c := cr.Choices[0]
	switch {
	case c.Message.Refusal != "":
		return Response{}, errors.New("openai-compatible: the model declined the request")
	case c.FinishReason == "length":
		return Response{}, errors.New("openai-compatible: the answer was cut off at max_tokens")
	}
	return Response{JSON: json.RawMessage(c.Message.Content), InputTokens: cr.Usage.PromptTokens, OutputTokens: cr.Usage.CompletionTokens}, nil
}

// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"encoding/json"
	"errors"
	"fmt"
)

// claudeArgs runs `claude -p` with the schema as structured output, no
// tools, no MCP servers and none of the user's settings, whose hooks and
// output style would otherwise run and shape the answer (spec §8.6).
func claudeArgs(req Request, model, _ string) ([]string, string, error) {
	schema, err := compactSchema(req.Schema)
	if err != nil {
		return nil, "", err
	}
	args := []string{
		"-p", "--output-format", "stream-json", "--verbose",
		"--json-schema", schema,
		"--system-prompt", req.System,
		"--tools", "",
		"--strict-mcp-config",
		"--disable-slash-commands",
		"--no-session-persistence",
		"--setting-sources", "",
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	return args, userText(req), nil
}

// claudeStructuredTool is the tool through which Claude Code returns the
// structured answer; it is the only tool call allowed.
const claudeStructuredTool = "StructuredOutput"

type claudeEvent struct {
	Type    string   `json:"type"`
	Subtype string   `json:"subtype"`
	Model   string   `json:"model"`
	Tools   []string `json:"tools"`
	Message struct {
		Content []struct {
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"content"`
	} `json:"message"`
	IsError          bool            `json:"is_error"`
	StructuredOutput json.RawMessage `json:"structured_output"`
	Usage            struct {
		InputTokens              int `json:"input_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		OutputTokens             int `json:"output_tokens"`
	} `json:"usage"`
}

type claudeParser struct {
	model  string
	result *claudeEvent
}

// event stops the run when the session offers a tool besides the
// structured answer, before the model can call it, and when the model
// calls one.
func (p *claudeParser) event(raw json.RawMessage) error {
	var e claudeEvent
	if err := json.Unmarshal(raw, &e); err != nil {
		return errors.New("malformed event")
	}
	switch e.Type {
	case "system":
		if e.Subtype == "init" {
			for _, t := range e.Tools {
				if t != claudeStructuredTool {
					return fmt.Errorf("%w: %s is offered", errToolCall, t)
				}
			}
			p.model = e.Model
		}
	case "assistant":
		for _, c := range e.Message.Content {
			if c.Type == "tool_use" && c.Name != claudeStructuredTool {
				return fmt.Errorf("%w: %s", errToolCall, c.Name)
			}
		}
	case "result":
		p.result = &e
	}
	return nil
}

func (p *claudeParser) answer() (Response, error) {
	result := p.result
	switch {
	case result == nil:
		return Response{}, errors.New("no result event")
	case result.IsError:
		return Response{}, fmt.Errorf("the run ended with %s", result.Subtype)
	case len(result.StructuredOutput) == 0 || string(result.StructuredOutput) == "null":
		return Response{}, errors.New("no structured answer")
	}
	u := result.Usage
	return Response{
		JSON:         result.StructuredOutput,
		InputTokens:  u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens,
		OutputTokens: u.OutputTokens,
		Model:        p.model,
	}, nil
}

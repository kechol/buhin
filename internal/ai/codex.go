// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// codexArgs runs `codex exec` with the schema as its output schema, a
// read-only sandbox, its shell tools disabled and the user's configuration
// and rules ignored (spec §8.6). codex takes no system text, so the system
// text precedes the evidence block in the prompt.
func codexArgs(req Request, model, tmp string) ([]string, string, error) {
	schema := filepath.Join(tmp, "schema.json")
	if err := os.WriteFile(schema, req.Schema, 0o600); err != nil {
		return nil, "", err
	}
	args := []string{
		"exec", "--json",
		"--output-schema", schema,
		"--sandbox", "read-only",
		"--ephemeral",
		"--skip-git-repo-check",
		"--ignore-user-config",
		"--ignore-rules",
		"--disable", "shell_tool",
		"--disable", "unified_exec",
		"--disable", "apps",
		"--disable", "plugins",
		"--disable", "browser_use",
		"--disable", "in_app_browser",
		"-c", `web_search="disabled"`,
	}
	if model != "" {
		args = append(args, "-m", model)
	}
	return append(args, "-"), req.System + "\n\n" + userText(req), nil
}

// codexAllowedItems are the items of a run that only answers; any other
// item (a command, a file change, an MCP call, a web search) is a tool.
var codexAllowedItems = map[string]bool{"agent_message": true, "reasoning": true}

type codexEvent struct {
	Type string `json:"type"`
	Item struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
	Usage struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
	Message string `json:"message"`
}

type codexParser struct {
	r         Response
	text      string
	completed bool
}

// event stops the run at the first item that is a tool, which an item
// reports when it starts, before the tool's work is done.
func (p *codexParser) event(raw json.RawMessage) error {
	var e codexEvent
	if err := json.Unmarshal(raw, &e); err != nil {
		return errors.New("malformed event")
	}
	switch e.Type {
	case "item.started", "item.updated", "item.completed":
		if !codexAllowedItems[e.Item.Type] {
			return fmt.Errorf("%w: %s", errToolCall, e.Item.Type)
		}
		if e.Type == "item.completed" && e.Item.Type == "agent_message" {
			p.text = e.Item.Text
		}
	case "turn.completed":
		p.completed = true
		p.r.InputTokens += e.Usage.InputTokens
		p.r.OutputTokens += e.Usage.OutputTokens
	case "turn.failed":
		return fmt.Errorf("the turn failed: %s", firstLine(e.Error.Message))
	case "error":
		return fmt.Errorf("error: %s", firstLine(e.Message))
	}
	return nil
}

func (p *codexParser) answer() (Response, error) {
	if !p.completed || p.text == "" {
		return Response{}, errors.New("no answer")
	}
	r := p.r
	r.JSON = json.RawMessage(p.text)
	return r, nil
}

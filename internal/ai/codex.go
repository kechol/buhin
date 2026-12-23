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

func parseCodex(events []json.RawMessage) (Response, error) {
	var r Response
	var answer string
	completed := false
	for _, raw := range events {
		var e codexEvent
		if err := json.Unmarshal(raw, &e); err != nil {
			return Response{}, errors.New("malformed event")
		}
		switch e.Type {
		case "item.started", "item.updated", "item.completed":
			if !codexAllowedItems[e.Item.Type] {
				return Response{}, fmt.Errorf("%w: %s", errToolCall, e.Item.Type)
			}
			if e.Type == "item.completed" && e.Item.Type == "agent_message" {
				answer = e.Item.Text
			}
		case "turn.completed":
			completed = true
			r.InputTokens += e.Usage.InputTokens
			r.OutputTokens += e.Usage.OutputTokens
		case "turn.failed":
			return Response{}, fmt.Errorf("the turn failed: %s", firstLine(e.Error.Message))
		case "error":
			return Response{}, fmt.Errorf("error: %s", firstLine(e.Message))
		}
	}
	if !completed || answer == "" {
		return Response{}, errors.New("no answer")
	}
	r.JSON = json.RawMessage(answer)
	return r, nil
}

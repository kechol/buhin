// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The live evaluations send test pages to a real model and cost tokens,
// so they run only when asked, outside CI. With BUHIN_EVAL_CLAUDE=1 the
// model is Claude through the claude CLI (claude -p); otherwise it is the
// AI configuration of the user running the test.

// liveLLM points buhin at the model of a live evaluation.
func liveLLM(t *testing.T) {
	t.Helper()
	if os.Getenv("BUHIN_EVAL_CLAUDE") == "1" {
		aiConfig(t, claudeLLM(t))
	}
}

// claudeLLM is an OpenAI-compatible endpoint that answers through claude
// -p with no tools, settings or MCP servers, enforcing the schema buhin
// sends.
func claudeLLM(t *testing.T) *httptest.Server {
	t.Helper()
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude CLI not found")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages       []struct{ Content string } `json:"messages"`
			ResponseFormat struct {
				JSONSchema struct {
					Schema json.RawMessage `json:"schema"`
				} `json:"json_schema"`
			} `json:"response_format"`
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &req); err != nil || len(req.Messages) != 2 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		cmd := exec.CommandContext(r.Context(), "claude", "-p", "--setting-sources=", "--tools", "", "--strict-mcp-config",
			"--no-session-persistence", "--output-format", "json",
			"--system-prompt", req.Messages[0].Content, "--json-schema", string(req.ResponseFormat.JSONSchema.Schema))
		cmd.Dir = t.TempDir()
		cmd.Stdin = strings.NewReader(req.Messages[1].Content)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			http.Error(w, fmt.Sprintf("claude: %v: %s", err, errb.String()), http.StatusBadGateway)
			return
		}
		var res struct {
			IsError          bool            `json:"is_error"`
			Result           string          `json:"result"`
			StructuredOutput json.RawMessage `json:"structured_output"`
			ModelUsage       map[string]any  `json:"modelUsage"`
			Usage            struct {
				InputTokens              int `json:"input_tokens"`
				CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
				CacheReadInputTokens     int `json:"cache_read_input_tokens"`
				OutputTokens             int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(out.Bytes(), &res); err != nil || res.IsError || len(res.StructuredOutput) == 0 {
			http.Error(w, fmt.Sprintf("claude answered %v: %s", err, res.Result), http.StatusBadGateway)
			return
		}
		for m := range res.ModelUsage {
			t.Logf("answered by %s", m)
		}
		u := res.Usage
		content, _ := json.Marshal(string(res.StructuredOutput))
		fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":%s},"finish_reason":"stop"}],"usage":{"prompt_tokens":%d,"completion_tokens":%d}}`,
			content, u.InputTokens+u.CacheCreationInputTokens+u.CacheReadInputTokens, u.OutputTokens)
	}))
	t.Cleanup(srv.Close)
	return srv
}

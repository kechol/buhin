// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/config"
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

// liveBundle uses real services that no rule covers; a real model cannot
// know the fictional ones of evalBundle. liveExpected are lower-case parts
// of their names.
var (
	liveBundle   = filepath.Join(goldenDir, "unlisted-services", "bundle")
	liveExpected = []string{"cusdis", "hyvor", "remark42", "pirsch", "counter"}
)

// TestEvalUnlistedLive runs the v0.3 loop with a real model on liveBundle:
// --ai must raise recall over the rules alone, and the proposals approved
// in review must detect nothing in the other golden bundles. Run with
// BUHIN_EVAL_LIVE=1.
func TestEvalUnlistedLive(t *testing.T) {
	if os.Getenv("BUHIN_EVAL_LIVE") != "1" {
		t.Skip("set BUHIN_EVAL_LIVE=1 (and BUHIN_EVAL_CLAUDE=1 for claude -p) to query a model")
	}
	liveLLM(t)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	matches := func(name string) string {
		for _, want := range liveExpected {
			if strings.Contains(strings.ToLower(name), want) {
				return want
			}
		}
		return ""
	}
	found := func(args ...string) []string {
		code, out, stderr := runCLI(t, "", slices.Concat([]string{"scan", liveBundle, "--json"}, args)...)
		if code != exitOK {
			t.Fatalf("exit %d: %s", code, stderr)
		}
		var r struct {
			Technologies []struct {
				ID                   *string
				Name, Source, Reason string
			} `json:"technologies"`
		}
		json.Unmarshal([]byte(out), &r)
		var got []string
		for _, d := range r.Technologies {
			t.Logf("%v: %s (%s) %q", args, d.Name, d.Source, d.Reason)
			if m := matches(d.Name); m != "" && !slices.Contains(got, m) {
				got = append(got, m)
			}
		}
		if stderr != "" {
			t.Logf("%v stderr: %s", args, stderr)
		}
		return got
	}
	rulesOnly := found()
	withAI := found("--ai", "--no-cache")
	if len(withAI) <= len(rulesOnly) {
		t.Errorf("--ai did not raise recall: rules %v, --ai %v", rulesOnly, withAI)
	}

	code, out, stderr := runCLI(t, "", "rules", "propose", liveBundle, "--negative", goldenDir)
	t.Logf("propose exit %d:\n%s%s", code, out, stderr)
	rs, err := loadRules()
	if err != nil {
		t.Fatal(err)
	}
	var review strings.Builder
	rv := &reviewer{in: bufio.NewReader(strings.NewReader(strings.Repeat("a\n", 10))), out: &review, cats: rs.Categories}
	if err := rv.run(true); err != nil {
		t.Fatal(err)
	}
	t.Logf("review:\n%s", review.String())
	approved, _ := filepath.Glob(filepath.Join(config.UserRulesDir(), "*.yaml"))
	afterReview := found()
	t.Logf("recall on %s (of %d): rules %d, --ai %d, rules after propose and review %d (%d rules approved)",
		liveBundle, len(liveExpected), len(rulesOnly), len(withAI), len(afterReview), len(approved))

	sites, _ := os.ReadDir(goldenDir)
	for _, s := range sites {
		if s.Name() == "unlisted-services" {
			continue
		}
		_, out, _ := runCLI(t, "", "scan", filepath.Join(goldenDir, s.Name(), "bundle"), "--json")
		for _, p := range approved {
			id := strings.TrimSuffix(filepath.Base(p), ".yaml")
			if strings.Contains(out, `"id":"`+id+`"`) {
				t.Errorf("approved rule %s detects a technology in %s", id, s.Name())
			}
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kechol/buhin/internal/evidence"
)

// aiConfig points the AI settings at srv for the rest of the test.
func aiConfig(t *testing.T, srv *httptest.Server) {
	t.Helper()
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	os.MkdirAll(filepath.Join(cfg, "buhin"), 0o755)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("BUHIN_TEST_AI_KEY", testAIKey)
	body := "ai:\n  provider: openai-compatible\n  model: test-model\n  api_key_env: BUHIN_TEST_AI_KEY\n  base_url: " + srv.URL + "\n"
	if err := os.WriteFile(filepath.Join(cfg, "buhin", "config.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestScanAIDryRun(t *testing.T) {
	var calls atomic.Int32
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer llm.Close()
	aiConfig(t, llm)
	bundle := filepath.Join("..", "..", "testdata", "golden", "react-vite", "bundle")
	_, plain, _ := runCLI(t, "", "scan", bundle, "--json")
	code, out, stderr := runCLI(t, "", "scan", bundle, "--json", "--ai", "--dry-run")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if calls.Load() != 0 {
		t.Fatal("--dry-run sent a request")
	}
	if !strings.Contains(stderr, "--ai --dry-run: ") || !strings.Contains(stderr, "input tokens") {
		t.Fatalf("no dry-run output:\n%s", stderr)
	}
	if !strings.Contains(stderr, "\n  e") {
		t.Errorf("no evidence lines:\n%s", stderr)
	}
	if out != plain {
		t.Errorf("--dry-run changed the result:\n%s\n%s", plain, out)
	}
}

func TestScanAINotConfigured(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	bundle := filepath.Join("..", "..", "testdata", "golden", "react-vite", "bundle")
	code, _, stderr := runCLI(t, "", "scan", bundle, "--json", "--ai", "--dry-run")
	if code != exitOK || !strings.Contains(stderr, "--ai --dry-run: ") {
		t.Fatalf("dry run without configuration: exit %d\n%s", code, stderr)
	}
}

const testAIKey = "placeholder-ai-credential-for-tests"

// chatBundle writes a bundle whose page loads a chat widget no rule knows.
func chatBundle(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	b := &evidence.Bundle{
		Manifest: evidence.Manifest{
			Input: "shop.example", Target: "https://shop.example/", FinalURL: "https://shop.example/",
			ScannedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Flags: []string{"ai"}, Status: evidence.StatusOK, StatusCode: 200,
		},
		Evidence: evidence.Finalize([]evidence.Evidence{
			{In: "html.script.src", Value: "https://widget.chat.example/v2/loader.js", URL: "https://shop.example/", Scope: evidence.ThirdParty, Mode: evidence.Passive},
			{In: "http.header", Name: "x-shop-node", Value: "n7", URL: "https://shop.example/", Scope: evidence.FirstParty, Mode: evidence.Passive},
		}, nil),
	}
	if err := evidence.Write(dir, b); err != nil {
		t.Fatal(err)
	}
	return dir
}

var widgetLine = regexp.MustCompile(`(?m)^(e\d+) \| html\.script\.src \| https://widget\.chat\.example`)

// llmServer answers like an OpenAI-compatible server with what answer
// returns for the system and user messages, reporting 321 input and 45
// output tokens.
func llmServer(t *testing.T, answer func(system, user string) string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &req); err != nil || len(req.Messages) != 2 {
			t.Errorf("request %s: %v", body, err)
			return
		}
		content, _ := json.Marshal(answer(req.Messages[0].Content, req.Messages[1].Content))
		fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":%s},"finish_reason":"stop"}],"usage":{"prompt_tokens":321,"completion_tokens":45}}`, content)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fakeLLM cites the widget's evidence line and a made-up ID; a non-zero
// status fails every call with it.
func fakeLLM(t *testing.T, status int, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	if status != 0 {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			http.Error(w, "unavailable", status)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	return llmServer(t, func(_, user string) string {
		calls.Add(1)
		m := widgetLine.FindStringSubmatch(user)
		if m == nil {
			t.Errorf("widget not in the prompt: %s", user)
			return ""
		}
		return fmt.Sprintf(`{"detections":[{"name":"ExampleChat","category":"live-chat","version":null,"certainty":"medium","evidence_ids":[%q],"reasoning":"loader of the vendor"},{"name":"Phantom","category":"cdn","version":null,"certainty":"high","evidence_ids":["e999"],"reasoning":"made up"}],"unknown":[]}`, m[1])
	})
}

type aiResult struct {
	Flags        []string `json:"flags"`
	Technologies []struct {
		ID       *string `json:"id"`
		Name     string  `json:"name"`
		Source   string  `json:"source"`
		Reason   string  `json:"reason"`
		Scope    string  `json:"scope"`
		Evidence []struct {
			ID string `json:"id"`
		} `json:"evidence"`
	} `json:"technologies"`
	Unexplained []struct {
		ID string `json:"id"`
		In string `json:"in"`
	} `json:"unexplained"`
	Warnings []string `json:"warnings"`
	AI       *struct {
		Model         string `json:"model"`
		PromptVersion int    `json:"prompt_version"`
		InputTokens   int    `json:"input_tokens"`
		Cached        bool   `json:"cached"`
	} `json:"ai"`
}

func scanAI(t *testing.T, args ...string) (aiResult, string) {
	t.Helper()
	code, out, stderr := runCLI(t, "", append([]string{"scan", "--json", "--ai"}, args...)...)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if strings.Contains(out+stderr, testAIKey) {
		t.Fatal("the API key reached the output")
	}
	var r aiResult
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return r, stderr
}

func TestScanAI(t *testing.T) {
	var calls atomic.Int32
	aiConfig(t, fakeLLM(t, 0, &calls))
	bundle := chatBundle(t)
	r, _ := scanAI(t, bundle)
	if len(r.Technologies) != 1 {
		t.Fatalf("technologies %+v", r.Technologies)
	}
	d := r.Technologies[0]
	if d.Name != "ExampleChat" || d.Source != "ai" || d.ID != nil || d.Reason == "" || d.Scope != "third-party" || len(d.Evidence) != 1 {
		t.Errorf("AI detection %+v", d)
	}
	for _, u := range r.Unexplained {
		if u.ID == d.Evidence[0].ID {
			t.Errorf("cited evidence still unexplained: %+v", r.Unexplained)
		}
	}
	if r.AI == nil || r.AI.Model != "test-model" || r.AI.PromptVersion != 1 || r.AI.InputTokens != 321 || r.AI.Cached {
		t.Errorf("ai %+v", r.AI)
	}
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "AI: 1 claims discarded by validation") {
		t.Errorf("warnings %v", r.Warnings)
	}
	if strings.Join(r.Flags, ",") != "ai" {
		t.Errorf("flags %v", r.Flags)
	}

	again, _ := scanAI(t, bundle)
	if calls.Load() != 1 || again.AI == nil || !again.AI.Cached || len(again.Technologies) != 1 {
		t.Errorf("second run: %d calls, ai %+v", calls.Load(), again.AI)
	}
	scanAI(t, bundle, "--no-cache")
	if calls.Load() != 2 {
		t.Errorf("--no-cache used the cache: %d calls", calls.Load())
	}

	code, text, stderr := runCLI(t, "", "scan", bundle, "--ai", "-v")
	if !strings.Contains(text, "[AI] ") {
		t.Errorf("text output does not mark AI (exit %d):\n%s\n%s", code, text, stderr)
	}
	_, plain, _ := runCLI(t, "", "scan", bundle, "--json")
	if strings.Contains(plain, `"ai"`) || strings.Contains(plain, "ExampleChat") {
		t.Errorf("a scan without --ai shows AI: %s", plain)
	}
}

func TestScanAIFailureKeepsRules(t *testing.T) {
	var calls atomic.Int32
	aiConfig(t, fakeLLM(t, http.StatusServiceUnavailable, &calls))
	r, _ := scanAI(t, chatBundle(t))
	if len(r.Technologies) != 0 || !strings.Contains(strings.Join(r.Warnings, "\n"), "AI judgment failed") {
		t.Errorf("result %+v", r)
	}
	if calls.Load() == 0 {
		t.Error("LLM not asked")
	}
}

func TestScanAIUnconfiguredWarns(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	r, stderr := scanAI(t, chatBundle(t))
	if r.AI != nil || len(r.Flags) != 0 || !strings.Contains(stderr, "AI is not configured") {
		t.Errorf("result %+v\n%s", r, stderr)
	}
}

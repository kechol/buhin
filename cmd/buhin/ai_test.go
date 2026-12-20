// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// aiConfig points the AI settings at srv for the rest of the test.
func aiConfig(t *testing.T, srv *httptest.Server) {
	t.Helper()
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	os.MkdirAll(filepath.Join(cfg, "buhin"), 0o755)
	body := "ai:\n  provider: openai-compatible\n  model: test-model\n  base_url: " + srv.URL + "\n"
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

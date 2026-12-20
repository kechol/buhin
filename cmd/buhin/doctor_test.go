// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctor(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("BUHIN_TEST_KEY", "sk-test-secret-value-0123456789")
	rulesDir := filepath.Join(cfg, "buhin", "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(rulesDir, "broken.yaml"), []byte("schema: buhin.rule/v1\nid: Broken\n"), 0o644)
	os.WriteFile(filepath.Join(cfg, "buhin", "config.yaml"), []byte("ai:\n  provider: anthropic\n  model: test-model\n  api_key_env: BUHIN_TEST_KEY\n"), 0o644)

	code, out, stderr := runCLI(t, "", "doctor")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{
		"\nrule pack   ",
		"\nuser rules  " + rulesDir + ": 1 files, 1 errors",
		"broken.yaml: error:",
		"\nAI          provider anthropic, model test-model, API key in BUHIN_TEST_KEY: set\n",
	} {
		if !strings.Contains("\n"+out, want) {
			t.Errorf("doctor output lacks %q:\n%s", want, out)
		}
	}
	if !strings.HasPrefix(out, "browser     ") {
		t.Errorf("no browser line:\n%s", out)
	}
	if strings.Contains(out+stderr, "sk-test-secret") {
		t.Fatal("doctor shows the API key")
	}

	os.Remove(filepath.Join(cfg, "buhin", "config.yaml"))
	if _, out, _ := runCLI(t, "", "doctor"); !strings.Contains(out, "AI          not configured") {
		t.Errorf("without configuration:\n%s", out)
	}
}

func TestLoadFileRejectsUnknownKeys(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	os.MkdirAll(filepath.Join(cfg, "buhin"), 0o755)
	os.WriteFile(filepath.Join(cfg, "buhin", "config.yaml"), []byte("ai:\n  api_key: oops\n"), 0o644)
	if _, out, _ := runCLI(t, "", "doctor"); !strings.Contains(out, "AI          error:") {
		t.Errorf("unknown key accepted:\n%s", out)
	}
}

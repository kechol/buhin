// SPDX-License-Identifier: GPL-3.0-only

package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	os.MkdirAll(filepath.Join(dir, "buhin"), 0o755)
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, "buhin", "config.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, env := range []string{"BUHIN_AI_PROVIDER", "BUHIN_AI_MODEL", "BUHIN_AI_API_KEY_ENV", "BUHIN_AI_BASE_URL", "BUHIN_AI_MAX_INPUT_TOKENS"} {
		t.Setenv(env, "")
		os.Unsetenv(env)
	}
}

func TestLoadAIPrecedence(t *testing.T) {
	writeConfig(t, "ai:\n  provider: anthropic\n  model: file-model\n  api_key_env: FILE_KEY\n  base_url: http://file.example\n")
	s, err := LoadAI()
	if err != nil {
		t.Fatal(err)
	}
	if s.Model != "file-model" || s.APIKeyEnv != "FILE_KEY" || s.MaxInputTokens != AIMaxInputTokens {
		t.Fatalf("file and defaults: %+v", s)
	}
	t.Setenv("BUHIN_AI_MODEL", "env-model")
	t.Setenv("BUHIN_AI_PROVIDER", "openai-compatible")
	t.Setenv("BUHIN_AI_MAX_INPUT_TOKENS", "1234")
	t.Setenv("BUHIN_AI_BASE_URL", "http://env.example/v1")
	if s, err = LoadAI(); err != nil {
		t.Fatal(err)
	}
	want := AISettings{Provider: "openai-compatible", Model: "env-model", APIKeyEnv: "FILE_KEY", BaseURL: "http://env.example/v1", MaxInputTokens: 1234}
	if *s != want {
		t.Fatalf("environment over file: %+v, want %+v", *s, want)
	}
}

func TestLoadAIFromEnvironmentOnly(t *testing.T) {
	writeConfig(t, "")
	if _, err := LoadAI(); !errors.Is(err, ErrAINotConfigured) {
		t.Fatalf("no configuration: %v", err)
	}
	t.Setenv("BUHIN_AI_PROVIDER", "anthropic")
	t.Setenv("BUHIN_AI_MODEL", "m")
	t.Setenv("BUHIN_AI_API_KEY_ENV", "BUHIN_TEST_KEY")
	t.Setenv("BUHIN_TEST_KEY", "sk-secret-value")
	s, err := LoadAI()
	if err != nil {
		t.Fatal(err)
	}
	if s.APIKey() != "sk-secret-value" {
		t.Fatalf("key not read from %s", s.APIKeyEnv)
	}
}

func TestLoadAIErrors(t *testing.T) {
	for _, c := range []struct{ body, env, want string }{
		{"ai:\n  provider: other\n  model: m\n", "", "unknown ai.provider"},
		{"ai:\n  provider: anthropic\n", "", "ai.model is not set"},
		{"ai:\n  provider: anthropic\n  model: m\n", "", "ai.api_key_env is not set"},
		{"ai:\n  provider: openai-compatible\n  model: m\n", "", "ai.base_url is not set"},
		{"ai:\n  provider: openai-compatible\n  model: m\n  base_url: http://x\n", "x", "BUHIN_AI_MAX_INPUT_TOKENS"},
		{"ai:\n  provider: openai-compatible\n  model: m\n  base_url: http://x\n  max_input_tokens: -1\n", "", "must be positive"},
	} {
		writeConfig(t, c.body)
		if c.env != "" {
			t.Setenv("BUHIN_AI_MAX_INPUT_TOKENS", c.env)
		}
		if _, err := LoadAI(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: error %v, want %q", c.body, err, c.want)
		}
	}
}

// A CLI provider signs in on its own and may use its default model, so it
// needs neither a model nor a key (spec §8.6).
func TestLoadAICLIProviders(t *testing.T) {
	for _, p := range []string{"claude-code", "codex"} {
		writeConfig(t, "ai:\n  provider: "+p+"\n")
		if _, err := LoadAI(); err != nil {
			t.Errorf("%s without model or key: %v", p, err)
		}
	}
}

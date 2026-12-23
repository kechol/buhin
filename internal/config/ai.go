// SPDX-License-Identifier: GPL-3.0-only

package config

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Providers are the values ai.provider accepts (spec §8.6).
var Providers = []string{"anthropic", "openai-compatible", "claude-code", "codex"}

// IsCLIProvider reports whether provider runs a coding agent's CLI, which
// signs in on its own and may use its default model (spec §8.6).
func IsCLIProvider(provider string) bool {
	return provider == "claude-code" || provider == "codex"
}

// AISettings is the AI configuration in effect: each BUHIN_AI_*
// environment variable over the configuration file over the defaults
// (spec §8.6). It holds the name of the API key's variable, never the key.
type AISettings struct {
	Provider       string
	Model          string
	APIKeyEnv      string
	BaseURL        string
	MaxInputTokens int
}

// ErrAINotConfigured is returned by LoadAI when no provider is set.
var ErrAINotConfigured = errors.New("AI is not configured")

// AISetupHint tells the user how to configure AI.
func AISetupHint() string {
	return fmt.Sprintf("set ai.provider (%s), ai.model and ai.api_key_env in %s, or the BUHIN_AI_* environment variables; check with buhin doctor",
		providerList(), FilePath())
}

// LoadAI resolves the AI settings. Without a provider it returns
// ErrAINotConfigured with the settings found so far.
func LoadAI() (*AISettings, error) {
	f, err := LoadFile()
	if err != nil {
		return nil, err
	}
	s := &AISettings{MaxInputTokens: AIMaxInputTokens}
	if f != nil {
		s.Provider, s.Model, s.APIKeyEnv, s.BaseURL = f.AI.Provider, f.AI.Model, f.AI.APIKeyEnv, f.AI.BaseURL
		if f.AI.MaxInputTokens != 0 {
			s.MaxInputTokens = f.AI.MaxInputTokens
		}
	}
	for env, field := range map[string]*string{
		"BUHIN_AI_PROVIDER":    &s.Provider,
		"BUHIN_AI_MODEL":       &s.Model,
		"BUHIN_AI_API_KEY_ENV": &s.APIKeyEnv,
		"BUHIN_AI_BASE_URL":    &s.BaseURL,
	} {
		if v, ok := os.LookupEnv(env); ok {
			*field = v
		}
	}
	if v, ok := os.LookupEnv("BUHIN_AI_MAX_INPUT_TOKENS"); ok {
		if s.MaxInputTokens, err = strconv.Atoi(v); err != nil {
			return nil, fmt.Errorf("BUHIN_AI_MAX_INPUT_TOKENS: %q is not a number", v)
		}
	}
	return s, s.check()
}

func (s *AISettings) check() error {
	switch s.Provider {
	case "":
		return ErrAINotConfigured
	}
	if !slices.Contains(Providers, s.Provider) {
		return fmt.Errorf("unknown ai.provider %q (use %s)", s.Provider, providerList())
	}
	if s.Model == "" && !IsCLIProvider(s.Provider) {
		return errors.New("ai.model is not set")
	}
	if s.Provider == "anthropic" && s.APIKeyEnv == "" {
		return errors.New("ai.api_key_env is not set")
	}
	if s.Provider == "openai-compatible" && s.BaseURL == "" {
		return errors.New("ai.base_url is not set")
	}
	if s.MaxInputTokens <= 0 {
		return fmt.Errorf("ai.max_input_tokens must be positive, not %d", s.MaxInputTokens)
	}
	return nil
}

func providerList() string {
	return strings.Join(Providers[:len(Providers)-1], ", ") + " or " + Providers[len(Providers)-1]
}

// APIKey reads the API key from the variable named by APIKeyEnv; it is
// read when a request is made and never kept.
func (s *AISettings) APIKey() string {
	if s.APIKeyEnv == "" {
		return ""
	}
	return os.Getenv(s.APIKeyEnv)
}

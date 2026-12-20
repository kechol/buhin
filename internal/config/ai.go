// SPDX-License-Identifier: GPL-3.0-only

package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

// Providers are the values ai.provider accepts (spec §8.6).
var Providers = []string{"anthropic", "openai-compatible"}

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
	return fmt.Sprintf("set ai.provider (%s or %s), ai.model and ai.api_key_env in %s, or the BUHIN_AI_* environment variables; check with buhin doctor",
		Providers[0], Providers[1], FilePath())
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
	case Providers[0], Providers[1]:
	default:
		return fmt.Errorf("unknown ai.provider %q (use %s or %s)", s.Provider, Providers[0], Providers[1])
	}
	if s.Model == "" {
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

// APIKey reads the API key from the variable named by APIKeyEnv; it is
// read when a request is made and never kept.
func (s *AISettings) APIKey() string {
	if s.APIKeyEnv == "" {
		return ""
	}
	return os.Getenv(s.APIKeyEnv)
}

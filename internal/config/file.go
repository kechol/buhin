// SPDX-License-Identifier: GPL-3.0-only

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// File is the configuration file, needed only for AI (spec §8.6).
type File struct {
	AI AI `yaml:"ai"`
}

// AI is the ai section of the configuration file. The API key itself is
// never stored: APIKeyEnv names the environment variable that holds it.
type AI struct {
	Provider       string `yaml:"provider"`
	Model          string `yaml:"model"`
	APIKeyEnv      string `yaml:"api_key_env"`
	MaxInputTokens int    `yaml:"max_input_tokens"`
	BaseURL        string `yaml:"base_url"`
}

// FilePath is $XDG_CONFIG_HOME/buhin/config.yaml.
func FilePath() string { return filepath.Join(ConfigDir(), "config.yaml") }

// LoadFile reads the configuration file; a missing file gives nil.
func LoadFile() (*File, error) {
	data, err := os.ReadFile(FilePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", FilePath(), err)
	}
	return &f, nil
}

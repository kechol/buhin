// SPDX-License-Identifier: GPL-3.0-only

package config

import (
	"os"
	"path/filepath"
)

// ConfigDir is $XDG_CONFIG_HOME/buhin, or ~/.config/buhin (spec §11.2).
func ConfigDir() string { return xdg("XDG_CONFIG_HOME", ".config") }

// DataDir is $XDG_DATA_HOME/buhin, or ~/.local/share/buhin.
func DataDir() string { return xdg("XDG_DATA_HOME", filepath.Join(".local", "share")) }

// CacheDir is $XDG_CACHE_HOME/buhin, or ~/.cache/buhin.
func CacheDir() string { return xdg("XDG_CACHE_HOME", ".cache") }

// UserRulesDir holds the user rules; proposals live in its proposed/.
func UserRulesDir() string { return filepath.Join(ConfigDir(), "rules") }

func xdg(env, fallback string) string {
	if d := os.Getenv(env); filepath.IsAbs(d) {
		return filepath.Join(d, "buhin")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "buhin")
	}
	return filepath.Join(home, fallback, "buhin")
}

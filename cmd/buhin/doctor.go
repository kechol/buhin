// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/go-rod/rod/lib/launcher"

	"github.com/kechol/buhin/internal/collect"
	"github.com/kechol/buhin/internal/config"
)

// runDoctor shows what scans depend on (spec §2.5): the browser, the rule
// pack, the user rules and the AI configuration, never the API key itself.
func runDoctor(s *streams) error {
	var b strings.Builder
	line := func(label, format string, args ...any) {
		fmt.Fprintf(&b, "%-11s %s\n", label, fmt.Sprintf(format, args...))
	}

	if p, ok := collect.BrowserPath(); ok {
		line("browser", "%s", p)
	} else if dl := launcher.NewBrowser().BinPath(); fileExists(dl) {
		line("browser", "%s (downloaded)", dl)
	} else {
		line("browser", "not found; --render downloads Chromium on first use")
	}

	if p, source, warnings, err := loadPack(); err != nil {
		line("rule pack", "error: %v", err)
	} else {
		line("rule pack", "%s, built %s, %d rules (%s)", p.Version, p.Built, len(p.Rules), source)
		for _, w := range warnings {
			line("", "warning: %s", w)
		}
	}

	dir := config.UserRulesDir()
	files, err := ruleFiles([]string{dir})
	switch {
	case err != nil:
		line("user rules", "error: %v", err)
	case len(files) == 0:
		line("user rules", "none in %s", dir)
	default:
		var problems strings.Builder
		c := &checker{noFix: true, out: io.Discard, errOut: &problems}
		if err := c.run(files); err != nil && c.errs == 0 {
			line("user rules", "error: %v", err)
		} else {
			line("user rules", "%s: %d files, %d errors, %d warnings", dir, len(files), c.errs, c.warns)
		}
		for p := range strings.Lines(problems.String()) {
			line("", "%s", strings.TrimSuffix(p, "\n"))
		}
	}

	switch f, err := config.LoadFile(); {
	case err != nil:
		line("AI", "error: %v", err)
	case f == nil:
		line("AI", "not configured (%s not found)", config.FilePath())
	case f.AI.Provider == "":
		line("AI", "not configured (%s has no ai.provider)", config.FilePath())
	default:
		key := "no api_key_env"
		if f.AI.APIKeyEnv != "" {
			key = fmt.Sprintf("API key in %s: not set", f.AI.APIKeyEnv)
			if os.Getenv(f.AI.APIKeyEnv) != "" {
				key = fmt.Sprintf("API key in %s: set", f.AI.APIKeyEnv)
			}
		}
		line("AI", "provider %s, model %s, %s", f.AI.Provider, f.AI.Model, key)
	}
	_, err = fmt.Fprint(s.out, b.String())
	return err
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

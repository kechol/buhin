// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"fmt"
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
		var out, problems bytes.Buffer
		c := &checker{noFix: true, out: &out, errOut: &problems}
		if err := c.run(files); err != nil && c.errs == 0 {
			line("user rules", "error: %v", err)
		} else {
			line("user rules", "%s: %s", dir, strings.TrimPrefix(strings.TrimSpace(out.String()), "checked "))
		}
		for _, p := range strings.Split(strings.TrimSpace(problems.String()), "\n") {
			if p != "" {
				line("", "%s", p)
			}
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
		key := "not set"
		if f.AI.APIKeyEnv == "" {
			key = "no api_key_env"
		} else if os.Getenv(f.AI.APIKeyEnv) != "" {
			key = "set"
		}
		line("AI", "provider %s, model %s, API key in %s: %s", f.AI.Provider, f.AI.Model, f.AI.APIKeyEnv, key)
	}
	_, err = fmt.Fprint(s.out, b.String())
	return err
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

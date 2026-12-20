// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kechol/buhin/internal/collect"
	"github.com/kechol/buhin/internal/config"
)

// activeConsentFile records, in the config directory, that the user
// confirmed the --active notice (spec §2.1).
const activeConsentFile = "active-consent"

// confirmActive asks once, on a terminal, that --active targets are limited
// to sites the user manages or may scan, and records the answer. Off a
// terminal it warns and goes on.
func confirmActive(in io.Reader, errw io.Writer, terminal bool) error {
	path := filepath.Join(config.ConfigDir(), activeConsentFile)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	const notice = "--active requests paths the pages do not reference, an error page and a TLS fingerprint. Scan only sites you manage or have permission to scan."
	if !terminal {
		fmt.Fprintf(errw, "warning: %s\n", notice)
		return nil
	}
	fmt.Fprintf(errw, "%s\nContinue? [y/N] ", notice)
	line, _ := bufio.NewReader(in).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return usageError("--active was not confirmed")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
}

// isTerminal reports whether v is a character device, such as a terminal.
func isTerminal(v any) bool {
	f, ok := v.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// probe sends the active-mode requests of a collected target and adds
// their evidence to it. The rules matched so far choose the probe paths,
// from the same evidence the target is judged on (spec §3.3, §4.1).
func (o *scanOptions) probe(ctx context.Context, input string, start time.Time, c *collect.Collection, rs *loadedRules, f *collect.Fetcher, stderr io.Writer) {
	ev, _ := bundleEvidence(o.bundle(input, start, c), rs)
	var robots *string
	for _, e := range c.Evidence {
		if e.In == "asset.file" && e.Path == "/robots.txt" {
			robots = &e.Value
		}
	}
	pev, sent, warnings := collect.Probe(ctx, f, cmp.Or(c.FinalURL, c.Target), c.Target, robots, rs.engine.ProbePaths(ev))
	c.Evidence = append(c.Evidence, pev...)
	c.Warnings = append(c.Warnings, warnings...)
	if o.verbose {
		for _, s := range sent {
			fmt.Fprintf(stderr, "active: %s\n", s)
		}
	}
}

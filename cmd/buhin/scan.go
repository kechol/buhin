// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bufio"
	"io"
	"os"
	"strings"
	"time"

	"github.com/kechol/buhin/internal/config"
	"github.com/spf13/cobra"
)

// scanOptions holds the options of spec §2.1.
type scanOptions struct {
	render       bool
	active       bool
	ai           bool
	dryRun       bool
	json         bool
	verbose      bool
	save         string
	inputFile    string
	headers      []string
	concurrency  int
	timeout      time.Duration
	noCache      bool
	insecure     bool
	allowPrivate bool
}

func newScanCmd(s *streams) *cobra.Command {
	o := &scanOptions{}
	cmd := &cobra.Command{
		Use:   "scan <target>...",
		Short: "Scan and judge targets (a URL, a host name or a bundle directory)",
		RunE: func(cmd *cobra.Command, args []string) error {
			targets, err := o.targets(args, s.in)
			if err != nil {
				return err
			}
			if err := o.validate(); err != nil {
				return err
			}
			return o.run(cmd.Context(), targets, s)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&o.render, "render", false, "run JavaScript in a headless browser")
	f.BoolVar(&o.active, "active", false, "probe paths specified by rules, fetch an error page and take JARM")
	f.BoolVar(&o.ai, "ai", false, "pass unexplained evidence to an LLM for identification")
	f.BoolVar(&o.dryRun, "dry-run", false, "with --ai, print what would be sent to the LLM instead of sending it")
	f.BoolVar(&o.json, "json", false, "write one target as one line of JSON (JSONL)")
	f.BoolVarP(&o.verbose, "verbose", "v", false, "add all evidence, low-confidence detections and unexplained evidence to text output")
	f.StringVar(&o.save, "save", "", "save the evidence bundle to `dir` (<dir>/<host>/ for several targets)")
	f.StringVarP(&o.inputFile, "input", "i", "", "read URLs from `file`, one per line, # starts a comment; - reads standard input")
	f.StringArrayVarP(&o.headers, "header", "H", nil, "add a request `header` (repeatable)")
	f.IntVarP(&o.concurrency, "concurrency", "c", config.Concurrency, "number of targets scanned in parallel")
	f.DurationVar(&o.timeout, "timeout", config.TargetTimeout, "time limit per target")
	f.BoolVar(&o.noCache, "no-cache", false, "neither read nor write the AI response cache")
	f.BoolVar(&o.insecure, "insecure", false, "skip TLS certificate verification")
	f.BoolVar(&o.allowPrivate, "allow-private", false, "allow private, loopback and link-local destinations")
	return cmd
}

func (o *scanOptions) validate() error {
	for _, f := range []struct {
		name string
		on   bool
	}{{"--render", o.render}, {"--active", o.active}, {"--ai", o.ai}} {
		if f.on {
			return notImplemented(f.name)
		}
	}
	if o.dryRun && !o.ai {
		return usageError("--dry-run is used with --ai")
	}
	if o.concurrency < 1 {
		return usageError("-c must be at least 1")
	}
	if o.timeout <= 0 {
		return usageError("--timeout must be positive")
	}
	for _, h := range o.headers {
		if name, _, ok := strings.Cut(h, ":"); !ok || strings.TrimSpace(name) == "" {
			return usageError("-H %q is not in the form 'Name: value'", h)
		}
	}
	return nil
}

// targets combines the arguments with the list read by -i.
func (o *scanOptions) targets(args []string, stdin io.Reader) ([]string, error) {
	targets := append([]string(nil), args...)
	if o.inputFile != "" {
		r := stdin
		if o.inputFile != "-" {
			f, err := os.Open(o.inputFile)
			if err != nil {
				return nil, usageError("%v", err)
			}
			defer f.Close()
			r = f
		}
		list, err := readTargets(r)
		if err != nil {
			return nil, err
		}
		targets = append(targets, list...)
	}
	if len(targets) == 0 {
		return nil, usageError("no target given")
	}
	return targets, nil
}

// readTargets reads one target per line, skipping blank lines and lines that
// start with #.
func readTargets(r io.Reader) ([]string, error) {
	var out []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out, sc.Err()
}

// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kechol/buhin/internal/ai"
	"github.com/kechol/buhin/internal/collect"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/report"
	"github.com/kechol/buhin/internal/scan"
)

// loadRules loads the rules a scan judges with. It is a variable so tests
// can supply rules.
var loadRules = scan.LoadRules

// npmRegistry answers the npm lookups of AI validation; tests replace it
// to stay off the network.
var npmRegistry ai.PackageChecker = ai.DefaultRegistry

// hostResolver resolves the host names scan connects to; nil is the
// system resolver. Golden-site generation replaces it to stay off the
// network.
var hostResolver collect.HostResolver

// run scans every target with -c in parallel and writes the results in
// input order as they become available.
func (o *scanOptions) run(ctx context.Context, targets []string, s *streams) error {
	if o.active && slices.ContainsFunc(targets, func(t string) bool { return !evidence.IsBundle(t) }) {
		if err := confirmActive(s.in, s.err, isTerminal(s.in) && isTerminal(s.err)); err != nil {
			return err
		}
	}
	rs, err := loadRules()
	if err != nil {
		return err
	}
	for _, w := range rs.Warnings {
		fmt.Fprintf(s.err, "warning: %s\n", w)
	}
	sc := scan.NewScanner(rs, collect.HTTPOptions{
		Version: version, Headers: o.headers, Insecure: o.insecure, AllowPrivate: o.allowPrivate,
		Resolver: hostResolver,
	}, s.err)
	defer sc.Close()
	co := o.collectOptions(s.err)
	var aj *ai.Judge
	if o.ai {
		aj = ai.NewJudge(rs.Categories, o.dryRun, o.noCache, npmRegistry, s.err)
	}
	saveDirs := o.saveDirs(targets)
	results := make([]*report.Result, len(targets))
	done := make([]chan struct{}, len(targets))
	for i := range done {
		done[i] = make(chan struct{})
	}
	sem := make(chan struct{}, o.concurrency)
	for i, t := range targets {
		go func() {
			defer close(done[i])
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = o.scanOne(ctx, t, saveDirs[i], sc, co, aj, s.err)
		}()
	}
	failed := false
	color := o.colorOutput(s.out)
	for i := range targets {
		<-done[i]
		r := results[i]
		failed = failed || r.Status != evidence.StatusOK
		var err error
		if o.json {
			err = report.WriteJSON(s.out, r)
		} else {
			if i > 0 {
				fmt.Fprintln(s.out)
			}
			err = report.WriteText(s.out, r, report.TextOptions{Verbose: o.verbose, Color: color})
		}
		if err != nil {
			return err
		}
	}
	if failed {
		return &exitError{code: exitPartial}
	}
	return nil
}

// collectOptions are the collection settings of the run's flags.
func (o *scanOptions) collectOptions(stderr io.Writer) scan.Options {
	co := scan.Options{Render: o.render, Active: o.active, Timeout: o.timeout, Headers: o.headers, Version: version}
	if o.verbose {
		co.ProbeLog = stderr
	}
	return co
}

// scanOne produces the result of one target: a bundle directory is judged
// again, anything else is collected first.
func (o *scanOptions) scanOne(ctx context.Context, input, saveDir string, sc *scan.Scanner, co scan.Options, aj *ai.Judge, stderr io.Writer) *report.Result {
	start := time.Now()
	rs := sc.Rules
	var b *evidence.Bundle
	var extra []string
	if evidence.IsBundle(input) {
		var err error
		if b, err = evidence.Read(input); err != nil {
			return scan.ErrorResult(input, err, o.headers, rs)
		}
		// Collection flags have nothing to collect from a bundle.
		for _, f := range co.Flags() {
			extra = append(extra, "--"+f+" is ignored when judging a bundle")
		}
	} else {
		var err error
		if b, err = sc.Collect(ctx, input, co); err != nil {
			return scan.ErrorResult(input, err, o.headers, rs)
		}
	}
	shown := evidence.NewRedactor(o.headers).Text(input)
	if saveDir != "" {
		if err := evidence.Write(saveDir, b); err != nil {
			extra = append(extra, fmt.Sprintf("bundle not saved: %v", err))
		} else {
			fmt.Fprintf(stderr, "saved bundle of %s to %s\n", shown, saveDir)
		}
	}
	r := scan.Judge(ctx, b, rs, extra, aj)
	r.Input = shown
	r.Elapsed = time.Since(start)
	return r
}

// saveDirs gives each target its --save directory: dir itself for one
// target, dir/<host>/ for several, with -2, -3 ... when a host repeats.
func (o *scanOptions) saveDirs(targets []string) []string {
	dirs := make([]string, len(targets))
	if o.save == "" {
		return dirs
	}
	if len(targets) == 1 {
		dirs[0] = o.save
		return dirs
	}
	seen := map[string]int{}
	for i, t := range targets {
		name := filepath.Base(filepath.Clean(t))
		if !evidence.IsBundle(t) {
			if n, err := collect.NormalizeTarget(t); err == nil {
				u, _ := url.Parse(n)
				name = u.Hostname()
			}
		}
		name = strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(name)
		if name == "" || name == "." || name == ".." {
			name = "target"
		}
		seen[name]++
		if seen[name] > 1 {
			name = fmt.Sprintf("%s-%d", name, seen[name])
		}
		dirs[i] = filepath.Join(o.save, name)
	}
	return dirs
}

// colorOutput colours text output on a terminal unless NO_COLOR is set.
func (o *scanOptions) colorOutput(w io.Writer) bool {
	return os.Getenv("NO_COLOR") == "" && isTerminal(w)
}

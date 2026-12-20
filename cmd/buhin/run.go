// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"cmp"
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
	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/report"
	"github.com/kechol/buhin/internal/scan"
	"golang.org/x/net/html"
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
	sc := newScanner(rs, collect.HTTPOptions{
		Version: version, Headers: o.headers, Insecure: o.insecure, AllowPrivate: o.allowPrivate,
		Resolver: hostResolver,
	}, s.err)
	defer sc.close()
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

// scanner runs the pipeline of one target (spec §3): it collects an
// input into a bundle, and judgeBundle judges a bundle into a result.
type scanner struct {
	rules           *scan.Rules
	plain, rendered collect.Options
	closeBrowser    func()
}

// newScanner prepares collection without and with a browser for
// --render. The browser starts when first used; close stops it.
func newScanner(rs *scan.Rules, hopts collect.HTTPOptions, notices io.Writer) *scanner {
	dnsClient, dnsErr := collect.SystemDNS()
	fetcher := collect.NewFetcher(hopts)
	plain := collect.Options{Fetcher: fetcher, DNS: dnsClient, DNSError: dnsErr}
	browser := collect.NewBrowser(fetcher, notices)
	rendered := plain
	rendered.Browser, rendered.Globals, rendered.DOMQueries = browser, rs.Engine.GlobalPaths(), rs.Engine.DOMQueries()
	return &scanner{rules: rs, plain: plain, rendered: rendered, closeBrowser: browser.Close}
}

func (s *scanner) close() { s.closeBrowser() }

// collectOptions are the collection settings of one target.
type collectOptions struct {
	render, active bool
	timeout        time.Duration
	// headers are the -H values, redacted in the bundle.
	headers []string
	// probeLog lists the --active requests sent; nil lists nothing.
	probeLog io.Writer
}

// flags lists the collection flags in result order. --ai is not one: it
// applies to judging, and a result says whether AI judged it.
func (o collectOptions) flags() []string {
	var f []string
	if o.render {
		f = append(f, "render")
	}
	if o.active {
		f = append(f, "active")
	}
	return f
}

// collectOptions are the collection settings of the run's flags.
func (o *scanOptions) collectOptions(stderr io.Writer) collectOptions {
	co := collectOptions{render: o.render, active: o.active, timeout: o.timeout, headers: o.headers}
	if o.verbose {
		co.probeLog = stderr
	}
	return co
}

// scanOne produces the result of one target: a bundle directory is judged
// again, anything else is collected first.
func (o *scanOptions) scanOne(ctx context.Context, input, saveDir string, sc *scanner, co collectOptions, aj *ai.Judge, stderr io.Writer) *report.Result {
	start := time.Now()
	rs := sc.rules
	var b *evidence.Bundle
	var extra []string
	if evidence.IsBundle(input) {
		var err error
		if b, err = evidence.Read(input); err != nil {
			return errorResult(input, err, o.headers, rs)
		}
		// Collection flags have nothing to collect from a bundle.
		for _, f := range co.flags() {
			extra = append(extra, "--"+f+" is ignored when judging a bundle")
		}
	} else {
		var err error
		if b, err = sc.collect(ctx, input, co); err != nil {
			return errorResult(input, err, o.headers, rs)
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
	r := judgeBundle(ctx, b, rs, extra, aj)
	r.Input = shown
	r.Elapsed = time.Since(start)
	return r
}

// collect collects a URL or host name into a bundle. It fails only when
// input is not a valid target.
func (s *scanner) collect(ctx context.Context, input string, o collectOptions) (*evidence.Bundle, error) {
	start := time.Now()
	target, err := collect.NormalizeTarget(input)
	if err != nil {
		return nil, err
	}
	copts := s.plain
	if o.render {
		copts = s.rendered
	}
	tctx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()
	c := collect.Collect(tctx, target, copts)
	if o.active && c.Status == evidence.StatusOK {
		s.probe(tctx, c, copts.Fetcher, o.probeLog)
	}
	return bundle(input, start, c, o), nil
}

// bundle records a collection as a redacted bundle. Live scans are judged
// from it too, so that judging a saved bundle again gives the same result.
func bundle(input string, start time.Time, c *collect.Collection, o collectOptions) *evidence.Bundle {
	red := evidence.NewRedactor(o.headers)
	b := &evidence.Bundle{
		Manifest: evidence.Manifest{
			Schema: evidence.BundleSchema, Input: input, Target: c.Target, FinalURL: c.FinalURL,
			ScannedAt: start.UTC().Truncate(time.Second), Flags: o.flags(), Version: version,
			Status: c.Status, Error: c.Error, StatusCode: c.StatusCode, Warnings: slices.Clone(c.Warnings),
		},
		Evidence:     evidence.Finalize(c.Evidence, red),
		HTML:         c.HTML,
		RenderedHTML: c.RenderedHTML,
	}
	red.Bundle(b)
	return b
}

// judgeBundle judges a bundle with the rules and, when aj is not nil, the
// AI step (spec §7). The result's flags are the bundle's collection flags
// (render, active), with ai when AI judged it this time.
func judgeBundle(ctx context.Context, b *evidence.Bundle, rs *scan.Rules, extra []string, aj *ai.Judge) *report.Result {
	m := b.Manifest
	ev, j, dw := ruleJudgment(b, rs)
	warnings := slices.Concat(m.Warnings, extra, dw)
	flags := slices.DeleteFunc(slices.Clone(m.Flags), func(f string) bool { return f != "render" && f != "active" })
	var info *report.AI
	if aj != nil {
		var aw []string
		aw, info = aj.Apply(ctx, m.Input, j, ev)
		warnings = append(warnings, aw...)
	}
	if info != nil {
		flags = append(flags, "ai")
	}
	r := report.New(report.Meta{
		Input: m.Input, Target: m.Target, Status: m.Status, Error: m.Error,
		ScannedAt: m.ScannedAt, Flags: flags, Rules: rs.Version, StatusCode: m.StatusCode,
	}, j, ev, warnings)
	r.AI = info
	return r
}

// ruleJudgment judges a bundle's evidence with the rules alone (spec §7.1
// without AI), in the modes the bundle was collected with.
func ruleJudgment(b *evidence.Bundle, rs *scan.Rules) ([]evidence.Evidence, *detect.Judgment, []string) {
	ev, warnings := bundleEvidence(b, rs)
	ev = evidence.Finalize(ev, nil)
	modes := map[evidence.Mode]bool{evidence.Passive: true, evidence.Assets: true}
	for _, f := range b.Manifest.Flags {
		modes[evidence.Mode(f)] = true
	}
	j := rs.Engine.Judge(ev, modes)
	j.Unexplain(ev)
	return ev, j, warnings
}

// bundleEvidence is the evidence of a bundle together with html.dom
// evaluated against its stored HTML and rendered DOM (spec §5.2).
func bundleEvidence(b *evidence.Bundle, rs *scan.Rules) ([]evidence.Evidence, []string) {
	dom, warnings := domEvidence(b.HTML, b.RenderedHTML, cmp.Or(b.Manifest.FinalURL, b.Manifest.Target), rs)
	return slices.Concat(b.Evidence, dom), warnings
}

// domEvidence evaluates html.dom against the fetched HTML (mode passive)
// and the rendered DOM (mode render) of the page at pageURL.
func domEvidence(fetched, rendered, pageURL string, rs *scan.Rules) (ev []evidence.Evidence, warnings []string) {
	add := func(src string, mode evidence.Mode) {
		if src == "" {
			return
		}
		if doc, err := html.Parse(strings.NewReader(src)); err == nil {
			dom, w := collect.DOMEvidence(doc, rs.Engine.DOMQueries(), pageURL, evidence.FirstParty, mode)
			ev = append(ev, dom...)
			warnings = append(warnings, w...)
		}
	}
	add(fetched, evidence.Passive)
	add(rendered, evidence.Render)
	return ev, warnings
}

// errorResult is the result of a target that could not be scanned, with
// the input and error redacted like a bundle.
func errorResult(input string, err error, headers []string, rs *scan.Rules) *report.Result {
	red := evidence.NewRedactor(headers)
	input = red.Text(input)
	return report.New(report.Meta{
		Input: input, Target: input, Status: evidence.StatusError, Error: red.Text(err.Error()),
		ScannedAt: time.Now().UTC().Truncate(time.Second), Rules: rs.Version,
	}, &detect.Judgment{}, nil, nil)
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

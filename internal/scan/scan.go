// SPDX-License-Identifier: GPL-3.0-only

// Package scan runs the pipeline of one target (spec §3): it loads the
// rules, collects an input into a bundle and judges a bundle into a result.
package scan

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/kechol/buhin/internal/ai"
	"github.com/kechol/buhin/internal/collect"
	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/report"
	"golang.org/x/net/html"
)

// Scanner collects inputs into bundles with one set of rules and HTTP
// options.
type Scanner struct {
	rules           *Rules
	plain, rendered collect.Options
	closeBrowser    func()
	// headers are the -H values, redacted in bundles.
	headers []string
	// version is the buhin version recorded in bundles.
	version string
}

// NewScanner prepares collection without and with a browser for
// Options.Render. The browser starts when first used; Close stops it.
func NewScanner(rs *Rules, hopts collect.HTTPOptions, notices io.Writer) *Scanner {
	dnsClient, dnsErr := collect.SystemDNS()
	fetcher := collect.NewFetcher(hopts)
	plain := collect.Options{Fetcher: fetcher, DNS: dnsClient, DNSError: dnsErr}
	browser := collect.NewBrowser(fetcher, notices)
	rendered := plain
	rendered.Browser, rendered.Globals, rendered.DOMQueries = browser, rs.Engine.GlobalPaths(), rs.Engine.DOMQueries()
	return &Scanner{rules: rs, plain: plain, rendered: rendered, closeBrowser: browser.Close, headers: hopts.Headers, version: hopts.Version}
}

// Close stops the browser, if it started.
func (s *Scanner) Close() { s.closeBrowser() }

// Options are the collection settings of one target.
type Options struct {
	Render, Active bool
	Timeout        time.Duration
	// ProbeLog lists the --active requests sent; nil lists nothing.
	ProbeLog io.Writer
}

// Flags lists the collection flags in result order. --ai is not one: it
// applies to judging, and a result says whether AI judged it.
func (o Options) Flags() []string {
	var f []string
	if o.Render {
		f = append(f, "render")
	}
	if o.Active {
		f = append(f, "active")
	}
	return f
}

// Collect collects a URL or host name into a bundle. It fails only when
// input is not a valid target.
func (s *Scanner) Collect(ctx context.Context, input string, o Options) (*evidence.Bundle, error) {
	start := time.Now()
	target, err := collect.NormalizeTarget(input)
	if err != nil {
		return nil, err
	}
	copts := s.plain
	if o.Render {
		copts = s.rendered
	}
	tctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	c := collect.Collect(tctx, target, copts)
	if o.Active && c.Status == evidence.StatusOK {
		s.probe(tctx, c, copts.Fetcher, o.ProbeLog)
	}
	return s.bundle(input, start, c, o), nil
}

// bundle records a collection as a redacted bundle. Live scans are judged
// from it too, so that judging a saved bundle again gives the same result.
func (s *Scanner) bundle(input string, start time.Time, c *collect.Collection, o Options) *evidence.Bundle {
	red := evidence.NewRedactor(s.headers)
	b := &evidence.Bundle{
		Manifest: evidence.Manifest{
			Schema: evidence.BundleSchema, Input: input, Target: c.Target, FinalURL: c.FinalURL,
			ScannedAt: start.UTC().Truncate(time.Second), Flags: o.Flags(), Version: s.version,
			Status: c.Status, Error: c.Error, StatusCode: c.StatusCode, Warnings: slices.Clone(c.Warnings),
		},
		Evidence:     evidence.Finalize(c.Evidence, red),
		HTML:         c.HTML,
		RenderedHTML: c.RenderedHTML,
	}
	red.Bundle(b)
	return b
}

// Judge judges a bundle with the rules and, when aj is not nil, the
// AI step (spec §7). The result's flags are the bundle's collection flags
// (render, active), with ai when AI judged it this time.
func Judge(ctx context.Context, b *evidence.Bundle, rs *Rules, extra []string, aj *ai.Judge) *report.Result {
	m := b.Manifest
	ev, j, dw := RuleJudgment(b, rs)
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

// RuleJudgment judges a bundle's evidence with the rules alone (spec §7.1
// without AI), in the modes the bundle was collected with.
func RuleJudgment(b *evidence.Bundle, rs *Rules) ([]evidence.Evidence, *detect.Judgment, []string) {
	ev, warnings := BundleEvidence(b, rs)
	ev = evidence.Finalize(ev, nil)
	modes := map[evidence.Mode]bool{evidence.Passive: true, evidence.Assets: true}
	for _, f := range b.Manifest.Flags {
		modes[evidence.Mode(f)] = true
	}
	j := rs.Engine.Judge(ev, modes)
	j.Unexplain(ev)
	return ev, j, warnings
}

// BundleEvidence is the evidence of a bundle together with html.dom
// evaluated against its stored HTML and rendered DOM (spec §5.2).
func BundleEvidence(b *evidence.Bundle, rs *Rules) ([]evidence.Evidence, []string) {
	dom, warnings := domEvidence(b.HTML, b.RenderedHTML, cmp.Or(b.Manifest.FinalURL, b.Manifest.Target), rs)
	return slices.Concat(b.Evidence, dom), warnings
}

// domEvidence evaluates html.dom against the fetched HTML (mode passive)
// and the rendered DOM (mode render) of the page at pageURL.
func domEvidence(fetched, rendered, pageURL string, rs *Rules) (ev []evidence.Evidence, warnings []string) {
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

// ErrorResult is the result of a target that could not be scanned, with
// the input and error redacted like a bundle.
func ErrorResult(input string, err error, headers []string, rs *Rules) *report.Result {
	red := evidence.NewRedactor(headers)
	input = red.Text(input)
	return report.New(report.Meta{
		Input: input, Target: input, Status: evidence.StatusError, Error: red.Text(err.Error()),
		ScannedAt: time.Now().UTC().Truncate(time.Second), Rules: rs.Version,
	}, &detect.Judgment{}, nil, nil)
}

// probe sends the active-mode requests of a collected target and adds
// their evidence to it. The rules matched so far, on the collected
// evidence and the html.dom matches, choose the probe paths (spec §3.3,
// §4.1).
func (s *Scanner) probe(ctx context.Context, c *collect.Collection, f *collect.Fetcher, log io.Writer) {
	page := cmp.Or(c.FinalURL, c.Target)
	dom, _ := domEvidence(c.HTML, c.RenderedHTML, page, s.rules)
	ev := slices.Concat(c.Evidence, dom)
	pev, sent, warnings := collect.Probe(ctx, f, page, c.Target, s.rules.Engine.ProbePaths(ev))
	c.Evidence = append(c.Evidence, pev...)
	c.Warnings = append(c.Warnings, warnings...)
	if log != nil {
		for _, p := range sent {
			fmt.Fprintf(log, "active: %s\n", p)
		}
	}
}

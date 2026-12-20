// SPDX-License-Identifier: GPL-3.0-only

package detect

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/rules"
)

// SelectorMode is the mode that produces each selector's evidence (§5.2).
var SelectorMode = map[string]evidence.Mode{
	"http.header": evidence.Passive, "http.cookie": evidence.Passive, "page.url": evidence.Passive,
	"html.meta": evidence.Passive, "html.script.src": evidence.Passive, "html.script.inline": evidence.Passive,
	"html.dom": evidence.Passive, "html.text": evidence.Passive, "html.raw": evidence.Passive,
	"dns.a": evidence.Passive, "dns.aaaa": evidence.Passive, "dns.cname": evidence.Passive, "dns.txt": evidence.Passive,
	"dns.mx": evidence.Passive, "dns.ns": evidence.Passive, "dns.caa": evidence.Passive,
	"tls.cert.issuer": evidence.Passive, "tls.cert.san": evidence.Passive,
	"css.var": evidence.Assets, "css.rule": evidence.Assets, "asset.bundle": evidence.Assets,
	"asset.sourcemap": evidence.Assets, "asset.favicon.mmh3": evidence.Assets, "asset.favicon.md5": evidence.Assets,
	"asset.file": evidence.Assets,
	"js.global":  evidence.Render, "net.request": evidence.Render,
	"tls.jarm": evidence.Active, "probe.body": evidence.Active, "probe.header": evidence.Active,
}

// signal is a compiled signal of one rule.
type signal struct {
	rule  *rules.Rule
	item  string // the id of the any item or none signal it belongs to
	sig   *rules.Signal
	match *Matcher
}

// item is an any item: one signal, or an all group.
type item struct {
	id      string
	weight  *float64
	signals []*signal
}

type compiledRule struct {
	rule *rules.Rule
	any  []*item
	none []*signal
}

// bucket holds the signals that apply to one (selector, discriminator).
type bucket struct {
	always    []*signal
	ac        *ahoCorasick
	byLiteral [][]*signal
}

// Engine matches a set of rules against evidence (spec §6.4, §3).
type Engine struct {
	rules    []*compiledRule
	byID     map[string]*compiledRule
	buckets  map[string]*bucket
	domQuery [][2]string
	globals  []string
	warnings []string
}

// NewEngine compiles rules. Rules whose signals fail to compile are
// skipped with a warning (Warnings).
func NewEngine(list []*rules.Rule) *Engine {
	e := &Engine{byID: map[string]*compiledRule{}, buckets: map[string]*bucket{}}
	lits := map[string][]string{}
	litSignals := map[string]map[string][]*signal{}
	dom := map[[2]string]bool{}
	globals := map[string]bool{}
	sorted := slices.Clone(list)
	slices.SortFunc(sorted, func(a, b *rules.Rule) int { return cmp.Compare(a.ID, b.ID) })
	for _, r := range sorted {
		cr, err := compileRule(r)
		if err != nil {
			e.warnings = append(e.warnings, fmt.Sprintf("rule %s skipped: %v", r.ID, err))
			continue
		}
		e.rules = append(e.rules, cr)
		e.byID[r.ID] = cr
		var all []*signal
		for _, it := range cr.any {
			all = append(all, it.signals...)
		}
		all = append(all, cr.none...)
		for _, s := range all {
			key := bucketKey(s.sig.In, s.sig.Name, s.sig.Path, s.sig.Select, s.sig.Attr)
			b := e.buckets[key]
			if b == nil {
				b = &bucket{}
				e.buckets[key] = b
				litSignals[key] = map[string][]*signal{}
			}
			if lit := s.match.Literal(); lit != "" {
				if litSignals[key][lit] == nil {
					lits[key] = append(lits[key], lit)
				}
				litSignals[key][lit] = append(litSignals[key][lit], s)
			} else {
				b.always = append(b.always, s)
			}
			switch s.sig.In {
			case "html.dom":
				dom[[2]string{s.sig.Select, s.sig.Attr}] = true
			case "js.global":
				globals[s.sig.Path] = true
			}
		}
	}
	for key, b := range e.buckets {
		if len(lits[key]) == 0 {
			continue
		}
		b.ac = newAhoCorasick(lits[key])
		for _, l := range lits[key] {
			b.byLiteral = append(b.byLiteral, litSignals[key][l])
		}
	}
	for q := range dom {
		e.domQuery = append(e.domQuery, q)
	}
	slices.SortFunc(e.domQuery, func(a, b [2]string) int { return slices.Compare(a[:], b[:]) })
	for g := range globals {
		e.globals = append(e.globals, g)
	}
	slices.Sort(e.globals)
	return e
}

func compileRule(r *rules.Rule) (*compiledRule, error) {
	if r.Detect == nil {
		return nil, fmt.Errorf("no detect section")
	}
	cr := &compiledRule{rule: r}
	compile := func(owner string, s *rules.Signal) (*signal, error) {
		m, err := Compile(s)
		if err != nil {
			return nil, fmt.Errorf("signal %s: %w", owner, err)
		}
		return &signal{rule: r, item: owner, sig: s, match: m}, nil
	}
	for i := range r.Detect.Any {
		s := &r.Detect.Any[i]
		it := &item{id: s.ID, weight: s.Weight}
		if s.IsGroup() {
			for j := range s.All {
				cs, err := compile(s.ID, &s.All[j])
				if err != nil {
					return nil, err
				}
				it.signals = append(it.signals, cs)
			}
		} else {
			cs, err := compile(s.ID, s)
			if err != nil {
				return nil, err
			}
			it.signals = []*signal{cs}
		}
		cr.any = append(cr.any, it)
	}
	for i := range r.Detect.None {
		cs, err := compile(r.Detect.None[i].ID, &r.Detect.None[i])
		if err != nil {
			return nil, err
		}
		cr.none = append(cr.none, cs)
	}
	return cr, nil
}

// bucketKey is the selector plus what discriminates evidence of it: the
// header, cookie or meta name, the path, or the CSS selector and attribute.
func bucketKey(in, name, path, sel, attr string) string {
	return strings.Join([]string{in, strings.ToLower(name), path, sel, attr}, "\x00")
}

// Warnings lists the rules that could not be compiled.
func (e *Engine) Warnings() []string { return e.warnings }

// DOMQueries lists every (CSS selector, attribute) the rules evaluate with
// html.dom, for the collector to turn into evidence.
func (e *Engine) DOMQueries() [][2]string { return e.domQuery }

// GlobalPaths lists every js.global path the rules reference (spec §4.4).
func (e *Engine) GlobalPaths() []string { return e.globals }

// ProbePaths lists the probe.* paths of the rules that matched, unsuppressed,
// in the first pass over ev, which holds no probe evidence yet (spec §3.3).
func (e *Engine) ProbePaths(ev []evidence.Evidence) []string {
	var paths []string
	for _, rm := range e.Match(ev, nil, firstPass).Rules {
		if rm.Suppressed != nil {
			continue
		}
		cr := e.byID[rm.Technology]
		for _, it := range cr.any {
			for _, s := range it.signals {
				if strings.HasPrefix(s.sig.In, "probe.") {
					paths = append(paths, s.sig.Path)
				}
			}
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// Rule returns a compiled rule's definition by id.
func (e *Engine) Rule(id string) *rules.Rule {
	if cr := e.byID[id]; cr != nil {
		return cr.rule
	}
	return nil
}

// Rules returns every compiled rule, sorted by id.
func (e *Engine) Rules() []*rules.Rule {
	out := make([]*rules.Rule, len(e.rules))
	for i, cr := range e.rules {
		out[i] = cr.rule
	}
	return out
}

// Hit is one signal (or all group) that matched.
type Hit struct {
	Technology string
	Signal     string
	Selector   string
	Weight     *float64
	Evidence   []string
	Version    string
	// VersionWeight is the weight of the signal that produced Version.
	VersionWeight *float64
	Identifiers   []Identifier
}

// Identifier is an account ID found by a signal's identifier (spec §6.2).
type Identifier struct {
	Type     string
	Value    string
	Evidence []string
}

// RuleMatch is the outcome of one rule.
type RuleMatch struct {
	Technology string
	Hits       []Hit
	// Suppressed is set when a none signal matched (spec §6.4).
	Suppressed *Hit
	// Unevaluated lists signals whose mode did not run (spec §5.2).
	Unevaluated []string
}

// MatchResult is the outcome of matching a set of rules.
type MatchResult struct {
	Rules    []RuleMatch
	Matched  map[string]bool // evidence IDs matched by any signal
	Warnings []string
}

type signalHit struct {
	evidence   string
	version    string
	identifier string
}

// Match evaluates the rules for which include returns true against the
// evidence. modes are the modes that ran; signals of other modes are not
// evaluated. The result is deterministic: rules by id, hits by signal id.
func (e *Engine) Match(ev []evidence.Evidence, modes map[evidence.Mode]bool, include func(*rules.Rule) bool) MatchResult {
	hits := map[*signal][]signalHit{}
	res := MatchResult{Matched: map[string]bool{}}
	warned := map[string]bool{}
	for i := range ev {
		x := &ev[i]
		b := e.buckets[bucketKey(x.In, x.Name, x.Path, x.Select, x.Attr)]
		if b == nil {
			continue
		}
		lower := strings.ToLower(x.Value)
		try := func(s *signal) {
			if !include(s.rule) {
				return
			}
			r := s.match.Match(x.Value, lower)
			if r.Warning != "" && !warned[r.Warning] {
				warned[r.Warning] = true
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s#%s: %s", s.rule.ID, s.item, r.Warning))
			}
			if r.OK {
				hits[s] = append(hits[s], signalHit{evidence: x.ID, version: r.Version, identifier: r.Identifier})
			}
		}
		for _, s := range b.always {
			try(s)
		}
		if b.ac != nil {
			b.ac.find(lower, func(p int32) {
				for _, s := range b.byLiteral[p] {
					try(s)
				}
			})
		}
	}
	for _, cr := range e.rules {
		if !include(cr.rule) {
			continue
		}
		rm := RuleMatch{Technology: cr.rule.ID}
		for _, it := range cr.any {
			h, ok := itemHit(it, hits)
			if ok {
				rm.Hits = append(rm.Hits, h)
			}
			for _, s := range it.signals {
				if !modes[SelectorMode[s.sig.In]] {
					rm.Unevaluated = append(rm.Unevaluated, it.id)
					break
				}
			}
		}
		for _, s := range cr.none {
			if h, ok := itemHit(&item{id: s.item, signals: []*signal{s}}, hits); ok && rm.Suppressed == nil {
				rm.Suppressed = &h
			}
			if !modes[SelectorMode[s.sig.In]] {
				rm.Unevaluated = append(rm.Unevaluated, s.item)
			}
		}
		if len(rm.Hits) == 0 {
			continue
		}
		for _, h := range rm.Hits {
			for _, id := range h.Evidence {
				res.Matched[id] = true
			}
		}
		res.Rules = append(res.Rules, rm)
	}
	slices.Sort(res.Warnings)
	return res
}

// itemHit reports whether every signal of an item matched, and collects
// their evidence and the version of the first signal that gave one.
func itemHit(it *item, hits map[*signal][]signalHit) (Hit, bool) {
	h := Hit{Technology: it.signals[0].rule.ID, Signal: it.id, Selector: it.signals[0].sig.In, Weight: it.weight}
	for _, s := range it.signals {
		got := hits[s]
		if len(got) == 0 {
			return Hit{}, false
		}
		for _, g := range got {
			h.Evidence = append(h.Evidence, g.evidence)
			if h.Version == "" && g.version != "" {
				h.Version = g.version
				h.VersionWeight = s.sig.Weight
			}
			if g.identifier != "" {
				h.Identifiers = append(h.Identifiers, Identifier{Type: s.sig.Identifier.Type, Value: g.identifier, Evidence: []string{g.evidence}})
			}
		}
	}
	slices.SortFunc(h.Evidence, compareEvidenceID)
	h.Evidence = slices.Compact(h.Evidence)
	return h, true
}

// compareEvidenceID orders e2 before e10.
func compareEvidenceID(a, b string) int {
	return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
}

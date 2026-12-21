// SPDX-License-Identifier: GPL-3.0-only

package detect

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/rules"
)

// Sources of a detection (spec §9.1).
const (
	SourceRule    = "rule"
	SourceImplied = "implied"
	SourceAI      = "ai"
)

// Ref is one piece of evidence cited by a detection. Rule is
// "technology#signal", or "implied-by:<technology>" with no evidence ID.
type Ref struct {
	ID     string
	Rule   string
	Weight float64
}

// Detection is one technology reported for a target.
type Detection struct {
	ID         string
	Name       string
	Categories []string
	Version    string
	CPE        string
	Confidence float64
	Source     string
	Scope      evidence.Scope
	Refs       []Ref
	Reason     string
}

// Suppressed is a detection withdrawn by a none signal or by excludes.
type Suppressed struct {
	Detection
	Reason string
}

// Judgment is the outcome of judging one target's evidence (spec §7).
type Judgment struct {
	Technologies []Detection
	Identifiers  []Identifier
	Suppressed   []Suppressed
	Unexplained  []evidence.Evidence
	Warnings     []string
}

func hasRequires(r *rules.Rule) bool {
	return r.Relations != nil && (len(r.Relations.Requires) > 0 || len(r.Relations.RequiresCategory) > 0)
}

// firstPass selects the rules of the first matching pass (spec §3.3).
func firstPass(r *rules.Rule) bool { return !hasRequires(r) }

// Judge runs steps 1 to 5 and 7 of spec §7.1. AI judgment (step 6) is
// applied by the caller between Judge and Unexplain.
func (e *Engine) Judge(ev []evidence.Evidence, modes map[evidence.Mode]bool) *Judgment {
	byID := make(map[string]*evidence.Evidence, len(ev))
	for i := range ev {
		byID[ev[i].ID] = &ev[i]
	}
	j := &Judgment{}
	first := e.Match(ev, modes, firstPass)
	j.Warnings = append(j.Warnings, first.Warnings...)
	direct := map[string]float64{}
	for _, rm := range first.Rules {
		if rm.Suppressed == nil {
			direct[rm.Technology] = e.combine(rm.Hits)
		}
	}
	satisfied := func(r *rules.Rule) bool {
		if !hasRequires(r) {
			return false
		}
		for _, p := range r.Relations.Requires {
			if direct[p] < config.RequiresMinConfidence {
				return false
			}
		}
		if len(r.Relations.RequiresCategory) == 0 {
			return true
		}
		for id, c := range direct {
			if c < config.RequiresMinConfidence {
				continue
			}
			if dr := e.Rule(id); dr != nil && slices.ContainsFunc(r.Relations.RequiresCategory, func(cat string) bool { return slices.Contains(dr.Categories, cat) }) {
				return true
			}
		}
		return false
	}
	second := e.Match(ev, modes, satisfied)
	j.Warnings = append(j.Warnings, second.Warnings...)

	dets := map[string]*Detection{}
	hitsOf := map[string][]Hit{}
	for _, rm := range slices.Concat(first.Rules, second.Rules) {
		d := e.detection(rm, byID)
		if rm.Suppressed != nil {
			j.Suppressed = append(j.Suppressed, Suppressed{Detection: *d, Reason: "none:" + rm.Technology + "#" + rm.Suppressed.Signal})
			continue
		}
		dets[d.ID] = d
		hitsOf[d.ID] = rm.Hits
	}
	e.applyImplies(dets)
	j.applyExcludes(e, dets)
	j.identifiers(dets, hitsOf)
	for _, d := range dets {
		j.Technologies = append(j.Technologies, *d)
	}
	SortDetections(j.Technologies)
	slices.SortFunc(j.Suppressed, func(a, b Suppressed) int { return cmp.Compare(a.ID, b.ID) })
	slices.Sort(j.Warnings)
	j.Warnings = slices.Compact(j.Warnings)
	return j
}

// identifiers gathers the identifiers of the hits of the detections that
// remain, merging equal (type, value) pairs.
func (j *Judgment) identifiers(dets map[string]*Detection, hitsOf map[string][]Hit) {
	byKey := map[[2]string]*Identifier{}
	for id := range dets {
		for _, h := range hitsOf[id] {
			for _, x := range h.Identifiers {
				k := [2]string{x.Type, x.Value}
				if byKey[k] == nil {
					byKey[k] = &Identifier{Type: x.Type, Value: x.Value}
				}
				byKey[k].Evidence = append(byKey[k].Evidence, x.Evidence...)
			}
		}
	}
	for _, x := range byKey {
		slices.SortFunc(x.Evidence, compareEvidenceID)
		x.Evidence = slices.Compact(x.Evidence)
		j.Identifiers = append(j.Identifiers, *x)
	}
	slices.SortFunc(j.Identifiers, func(a, b Identifier) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.Value, b.Value))
	})
}

// SortDetections orders by confidence, descending, then by name (§9.1).
func SortDetections(d []Detection) {
	slices.SortFunc(d, func(a, b Detection) int {
		return cmp.Or(cmp.Compare(b.Confidence, a.Confidence), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
}

// Unexplain records the evidence that no detection or suppression cites
// and that is not on the exclusion list (spec §7.1 step 7).
func (j *Judgment) Unexplain(ev []evidence.Evidence) {
	cited := map[string]bool{}
	for _, d := range j.Technologies {
		for _, r := range d.Refs {
			cited[r.ID] = true
		}
	}
	for _, s := range j.Suppressed {
		for _, r := range s.Refs {
			cited[r.ID] = true
		}
	}
	j.Unexplained = nil
	for _, x := range ev {
		if !cited[x.ID] && !Excluded(x) {
			j.Unexplained = append(j.Unexplained, x)
		}
	}
}

func (e *Engine) detection(rm RuleMatch, byID map[string]*evidence.Evidence) *Detection {
	r := e.Rule(rm.Technology)
	d := &Detection{ID: r.ID, Name: r.Name, Categories: r.Categories, Source: SourceRule, Scope: evidence.ThirdParty}
	d.Confidence = e.combine(rm.Hits)
	bestWeight := -1.0
	for _, h := range rm.Hits {
		w := e.hitWeight(h)
		for _, id := range h.Evidence {
			d.Refs = append(d.Refs, Ref{ID: id, Rule: r.ID + "#" + h.Signal, Weight: w})
			if x := byID[id]; x != nil && x.Scope == evidence.FirstParty {
				d.Scope = evidence.FirstParty
			}
		}
		if h.Version == "" {
			continue
		}
		if h.VersionWeight != nil {
			w = *h.VersionWeight
		}
		if w > bestWeight || w == bestWeight && moreDetailed(h.Version, d.Version) {
			bestWeight, d.Version = w, h.Version
		}
	}
	slices.SortStableFunc(d.Refs, func(a, b Ref) int { return compareEvidenceID(a.ID, b.ID) })
	d.CPE = cpe(r, d.Version)
	return d
}

// moreDetailed reports whether version a has more components than b.
func moreDetailed(a, b string) bool {
	return strings.Count(a, ".") > strings.Count(b, ".")
}

func cpe(r *rules.Rule, version string) string {
	if r.Meta == nil || r.Meta.CPE == "" {
		return ""
	}
	if version == "" || strings.ContainsAny(version, "<>=") {
		return r.Meta.CPE
	}
	return r.Meta.CPE + ":" + version
}

// combine is C = 1 − Π(1 − w·d) over the hits, where d is 1 for the
// heaviest hit of each selector and config.SameSelectorDecay for the rest
// (spec §7.2).
func (e *Engine) combine(hits []Hit) float64 {
	bySel := map[string][]float64{}
	for _, h := range hits {
		bySel[h.Selector] = append(bySel[h.Selector], e.hitWeight(h))
	}
	p := 1.0
	for _, ws := range bySel {
		slices.SortFunc(ws, func(a, b float64) int { return cmp.Compare(b, a) })
		for i, w := range ws {
			d := 1.0
			if i > 0 {
				d = config.SameSelectorDecay
			}
			p *= 1 - w*d
		}
	}
	return round(1 - p)
}

// Combine is the confidence of two independent indications of one
// technology, rounded like every confidence in a judgment.
func Combine(a, b float64) float64 {
	return round(1 - (1-a)*(1-b))
}

// round keeps confidences stable across platforms and readable in output.
func round(x float64) float64 {
	return math.Round(x*1e4) / 1e4
}

func (e *Engine) hitWeight(h Hit) float64 {
	if h.Weight != nil {
		return *h.Weight
	}
	cr := e.byID[h.Technology]
	for _, it := range cr.any {
		if it.id != h.Signal {
			continue
		}
		w := 0.0
		for _, s := range it.signals {
			w = max(w, DefaultWeight(s.sig))
		}
		return w
	}
	return config.WeightBody
}

// DefaultWeight is the weight of a signal without one (spec §7.2).
func DefaultWeight(s *rules.Signal) float64 {
	switch s.In {
	case "asset.favicon.mmh3", "asset.favicon.md5":
		return config.WeightHash
	case "dns.cname":
		return config.WeightCNAME
	case "js.global":
		if s.Version != "" {
			return config.WeightGlobalVersion
		}
		return config.WeightValue
	case "http.header":
		if s.Exists {
			return config.WeightVendorHeader
		}
		return config.WeightValue
	case "html.meta":
		return config.WeightMeta
	case "html.script.src", "net.request", "asset.sourcemap", "asset.bundle", "css.var":
		return config.WeightReference
	case "dns.txt", "dns.ns", "dns.mx", "probe.body", "probe.header":
		return config.WeightValue
	case "http.cookie", "html.dom", "page.url":
		return config.WeightWeak
	case "tls.cert.issuer", "tls.cert.san", "tls.jarm", "dns.a", "dns.aaaa", "dns.caa":
		return config.WeightInfra
	}
	return config.WeightBody
}

// applyImplies adds implied technologies (spec §7.3). The confidence an
// implication gives is the implying technology's confidence times the
// implication's weight; along a chain the factors multiply, and several
// implications combine like independent signals. Cycles stop at technologies
// already on the path.
func (e *Engine) applyImplies(dets map[string]*Detection) {
	type contribution struct {
		from string
		c    float64
	}
	implied := map[string][]contribution{}
	sources := make([]string, 0, len(dets))
	for id := range dets {
		sources = append(sources, id)
	}
	slices.Sort(sources)
	var walk func(id string, c float64, path map[string]bool)
	walk = func(id string, c float64, path map[string]bool) {
		r := e.Rule(id)
		if r == nil || r.Relations == nil {
			return
		}
		for _, im := range r.Relations.Implies {
			if path[im.ID] || e.Rule(im.ID) == nil {
				continue
			}
			w := 1.0
			if im.Weight != nil {
				w = *im.Weight
			}
			ic := c * w
			implied[im.ID] = append(implied[im.ID], contribution{from: id, c: ic})
			path[im.ID] = true
			walk(im.ID, ic, path)
			delete(path, im.ID)
		}
	}
	for _, id := range sources {
		walk(id, dets[id].Confidence, map[string]bool{id: true})
	}
	ids := make([]string, 0, len(implied))
	for id := range implied {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		d := dets[id]
		if d == nil {
			r := e.Rule(id)
			d = &Detection{ID: id, Name: r.Name, Categories: r.Categories, Source: SourceImplied, Scope: evidence.ThirdParty, CPE: cpe(r, "")}
			dets[id] = d
		}
		p := 1 - d.Confidence
		from := map[string]bool{}
		for _, c := range implied[id] {
			p *= 1 - c.c
			from[c.from] = true
		}
		d.Confidence = round(1 - p)
		if d.Source == SourceImplied {
			for _, f := range slices.Sorted(maps.Keys(from)) {
				d.Refs = append(d.Refs, Ref{Rule: "implied-by:" + f})
			}
		}
	}
	// An implied technology is first-party when one that implies it is;
	// repeat until no scope changes, since chains are not in id order.
	for changed := true; changed; {
		changed = false
		for _, id := range ids {
			d := dets[id]
			if d.Source != SourceImplied || d.Scope == evidence.FirstParty {
				continue
			}
			for _, c := range implied[id] {
				if src := dets[c.from]; src != nil && src.Scope == evidence.FirstParty {
					d.Scope, changed = evidence.FirstParty, true
					break
				}
			}
		}
	}
}

// applyExcludes withdraws a technology when another detected one excludes
// it with an equal or higher confidence (spec §7.3).
func (j *Judgment) applyExcludes(e *Engine, dets map[string]*Detection) {
	order := make([]*Detection, 0, len(dets))
	for _, d := range dets {
		order = append(order, d)
	}
	slices.SortFunc(order, func(a, b *Detection) int {
		return cmp.Or(cmp.Compare(b.Confidence, a.Confidence), cmp.Compare(a.ID, b.ID))
	})
	for _, d := range order {
		if dets[d.ID] == nil {
			continue
		}
		r := e.Rule(d.ID)
		if r == nil || r.Relations == nil {
			continue
		}
		for _, x := range r.Relations.Excludes {
			other := dets[x]
			if other == nil || d.Confidence < other.Confidence {
				continue
			}
			delete(dets, x)
			j.Suppressed = append(j.Suppressed, Suppressed{Detection: *other, Reason: "excluded-by:" + d.ID})
		}
	}
}

// Band is the text band of a confidence (spec §7.2), or "" below possible.
func Band(c float64) string {
	switch {
	case c >= config.BandConfirmed:
		return "confirmed"
	case c >= config.BandLikely:
		return "likely"
	case c >= config.BandPossible:
		return "possible"
	}
	return ""
}

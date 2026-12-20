// SPDX-License-Identifier: GPL-3.0-only

// Package wappalyzer converts the Wappalyzer rule format of
// enthec/webappanalyzer to buhin rules (spec §6.7).
package wappalyzer

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/rules"
)

// Repository is the upstream repository recorded in provenance.
const Repository = "https://github.com/enthec/webappanalyzer"

// License is the license of the upstream rule data.
const License = "GPL-3.0"

// Quarantined is a pattern, relation or technology that was not imported.
type Quarantined struct {
	Technology string `json:"technology"`
	Field      string `json:"field,omitempty"`
	Pattern    string `json:"pattern,omitempty"`
	Reason     string `json:"reason"`
}

// Stats summarises a conversion.
type Stats struct {
	Technologies   int            `json:"technologies"`
	Rules          int            `json:"rules"`
	Merged         []string       `json:"merged"`
	Signals        int            `json:"signals"`
	Operators      map[string]int `json:"operators"`
	Fallback       int            `json:"fallback"`
	Ternaries      int            `json:"ternaries"`
	Quarantined    int            `json:"quarantined"`
	QuarantinedIDs int            `json:"quarantined_technologies"`
}

// Result is a converted rule set.
type Result struct {
	Rules      []*rules.Rule
	Categories rules.Categories
	Quarantine []Quarantined
	Stats      Stats
}

type technology struct {
	Cats             []int           `json:"cats"`
	Website          string          `json:"website"`
	Description      string          `json:"description"`
	CPE              string          `json:"cpe"`
	SaaS             *bool           `json:"saas"`
	OSS              *bool           `json:"oss"`
	Pricing          []string        `json:"pricing"`
	Implies          json.RawMessage `json:"implies"`
	Requires         json.RawMessage `json:"requires"`
	Excludes         json.RawMessage `json:"excludes"`
	RequiresCategory []int           `json:"requiresCategory"`

	Headers    map[string]json.RawMessage `json:"headers"`
	Cookies    map[string]json.RawMessage `json:"cookies"`
	Meta       map[string]json.RawMessage `json:"meta"`
	ScriptSrc  json.RawMessage            `json:"scriptSrc"`
	Scripts    json.RawMessage            `json:"scripts"`
	HTML       json.RawMessage            `json:"html"`
	Text       json.RawMessage            `json:"text"`
	URL        json.RawMessage            `json:"url"`
	DOM        json.RawMessage            `json:"dom"`
	JS         map[string]json.RawMessage `json:"js"`
	XHR        json.RawMessage            `json:"xhr"`
	DNS        map[string]json.RawMessage `json:"dns"`
	CertIssuer json.RawMessage            `json:"certIssuer"`
	Robots     json.RawMessage            `json:"robots"`
	CSS        json.RawMessage            `json:"css"`
	Probe      map[string]json.RawMessage `json:"probe"`
}

type category struct {
	Name string `json:"name"`
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// Slug is the ID of a technology or category name: lower-cased, with runs
// of other characters replaced by one '-'.
func Slug(name string) string {
	return strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(name), "-"), "-")
}

// Convert reads src/technologies/*.json and src/categories.json under dir.
func Convert(dir, commit string) (*Result, error) {
	techs := map[string]technology{}
	files, err := filepath.Glob(filepath.Join(dir, "src", "technologies", "*.json"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s: no src/technologies/*.json", dir)
	}
	for _, f := range files {
		var m map[string]technology
		if err := readJSON(f, &m); err != nil {
			return nil, err
		}
		for name, t := range m {
			if _, dup := techs[name]; dup {
				return nil, fmt.Errorf("%s: technology %q defined twice", f, name)
			}
			techs[name] = t
		}
	}
	var cats map[string]category
	if err := readJSON(filepath.Join(dir, "src", "categories.json"), &cats); err != nil {
		return nil, err
	}
	c := &converter{res: &Result{Categories: rules.Categories{}, Stats: Stats{Operators: map[string]int{}, Merged: []string{}}}, catSlug: map[int]string{}}
	for id, cat := range cats {
		n, err := strconv.Atoi(id)
		if err != nil {
			return nil, fmt.Errorf("categories.json: category id %q is not a number", id)
		}
		slug := Slug(cat.Name)
		if _, dup := c.res.Categories[slug]; dup || slug == "" {
			return nil, fmt.Errorf("categories.json: category %q has a duplicate or empty slug %q", cat.Name, slug)
		}
		c.res.Categories[slug] = rules.Category{Name: cat.Name, Wappalyzer: n}
		c.catSlug[n] = slug
	}
	c.convert(techs, commit)
	return c.res, nil
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

type converter struct {
	res     *Result
	catSlug map[int]string
}

func (c *converter) quarantine(tech, field, pattern, reason string) {
	c.res.Quarantine = append(c.res.Quarantine, Quarantined{tech, field, pattern, reason})
}

// convert groups technologies by ID. Names that differ only in case or
// punctuation are the same technology entered twice upstream and become
// one rule: the name and meta come from the first name in byte order, and
// the signals of every entry are numbered in that order.
func (c *converter) convert(techs map[string]technology, commit string) {
	c.res.Stats.Technologies = len(techs)
	groups := map[string][]string{}
	for name := range techs {
		groups[Slug(name)] = append(groups[Slug(name)], name)
	}
	ids := make([]string, 0, len(groups))
	for id, names := range groups {
		slices.Sort(names)
		if id == "" {
			for _, n := range names {
				c.quarantine(n, "", "", "name has no letters or digits for an id")
			}
			continue
		}
		if len(names) > 1 {
			c.res.Stats.Merged = append(c.res.Stats.Merged, strings.Join(names, " + "))
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	slices.Sort(c.res.Stats.Merged)
	built := map[string]*rules.Rule{}
	for _, id := range ids {
		names := groups[id]
		r := &rules.Rule{Schema: rules.SchemaID, ID: id, Name: names[0], Detect: &rules.Detect{}}
		counters := map[string]int{}
		for _, n := range names {
			t := techs[n]
			r.Detect.Any = append(r.Detect.Any, c.signals(n, t, counters)...)
			for _, cat := range t.Cats {
				if slug, ok := c.catSlug[cat]; !ok {
					c.quarantine(n, "cats", strconv.Itoa(cat), "unknown category")
				} else if !slices.Contains(r.Categories, slug) {
					r.Categories = append(r.Categories, slug)
				}
			}
		}
		if len(r.Detect.Any) == 0 {
			c.quarantine(names[0], "", "", "no importable detection pattern")
			c.res.Stats.QuarantinedIDs++
			continue
		}
		if len(r.Categories) == 0 {
			c.quarantine(names[0], "cats", "", "no known category")
			c.res.Stats.QuarantinedIDs++
			continue
		}
		r.Meta = c.meta(names[0], techs[names[0]])
		r.Provenance = &rules.Provenance{Origin: rules.OriginImported, License: License, Source: &rules.Source{Repository: Repository, Commit: commit}}
		built[id] = r
	}
	for _, id := range ids {
		r := built[id]
		if r == nil {
			continue
		}
		for _, n := range groups[id] {
			c.relations(r, n, techs[n], built)
		}
		c.res.Rules = append(c.res.Rules, r)
		c.res.Stats.Signals += len(r.Detect.Any)
	}
	c.res.Stats.Rules = len(c.res.Rules)
	slices.SortFunc(c.res.Quarantine, func(a, b Quarantined) int {
		return cmp.Or(cmp.Compare(a.Technology, b.Technology), cmp.Compare(a.Field, b.Field), cmp.Compare(a.Pattern, b.Pattern), cmp.Compare(a.Reason, b.Reason))
	})
	c.res.Quarantine = slices.Compact(c.res.Quarantine)
	c.res.Stats.Quarantined = len(c.res.Quarantine)
}

func (c *converter) meta(name string, t technology) *rules.Meta {
	m := &rules.Meta{Website: t.Website, OSS: t.OSS, SaaS: t.SaaS, Pricing: t.Pricing, Description: t.Description}
	if t.CPE != "" {
		if strings.HasPrefix(t.CPE, "cpe:2.3:") {
			m.CPE = t.CPE
		} else {
			c.quarantine(name, "cpe", t.CPE, "not a CPE 2.3 name")
		}
	}
	if m.Website == "" && m.CPE == "" && m.OSS == nil && m.SaaS == nil && len(m.Pricing) == 0 && m.Description == "" {
		return nil
	}
	return m
}

// field describes how one Wappalyzer field maps to a selector.
type field struct {
	name string
	in   string
}

// signals converts every detection field of t in the order of spec §6.7.
// IDs are the field name and the pattern's position in it; a quarantined
// pattern keeps its position so later IDs do not shift.
func (c *converter) signals(tech string, t technology, counters map[string]int) []rules.Signal {
	var out []rules.Signal
	add := func(fieldName string, base rules.Signal, raw string) {
		n := counters[fieldName]
		counters[fieldName]++
		base.ID = fieldName + "-" + strconv.Itoa(n)
		sigs, reason := c.signal(base, raw)
		if reason != "" {
			c.quarantine(tech, fieldName, raw, reason)
			return
		}
		out = append(out, sigs...)
	}
	named := func(fieldName, in string, m map[string]json.RawMessage, key func(string) rules.Signal) {
		for _, k := range sortedKeys(m) {
			vals, err := stringsOf(m[k])
			if err != nil {
				counters[fieldName]++
				c.quarantine(tech, fieldName, k, err.Error())
				continue
			}
			for _, v := range vals {
				s := key(k)
				s.In = in
				add(fieldName, s, v)
			}
		}
	}
	list := func(fieldName, in string, raw json.RawMessage, base rules.Signal) {
		vals, err := stringsOf(raw)
		if err != nil {
			c.quarantine(tech, fieldName, "", err.Error())
			return
		}
		for _, v := range vals {
			s := base
			s.In = in
			add(fieldName, s, v)
		}
	}
	named("headers", "http.header", t.Headers, func(k string) rules.Signal { return rules.Signal{Name: strings.ToLower(strings.TrimSpace(k))} })
	named("cookies", "http.cookie", t.Cookies, func(k string) rules.Signal { return rules.Signal{Name: strings.TrimSpace(k)} })
	named("meta", "html.meta", t.Meta, func(k string) rules.Signal { return rules.Signal{Name: strings.ToLower(strings.TrimSpace(k))} })
	list("scriptSrc", "html.script.src", t.ScriptSrc, rules.Signal{})
	list("scripts", "html.script.inline", t.Scripts, rules.Signal{})
	list("html", "html.raw", t.HTML, rules.Signal{})
	list("text", "html.text", t.Text, rules.Signal{})
	list("url", "page.url", t.URL, rules.Signal{})
	out = append(out, c.dom(tech, t.DOM, counters)...)
	named("js", "js.global", t.JS, func(k string) rules.Signal { return rules.Signal{Path: k} })
	list("xhr", "net.request", t.XHR, rules.Signal{})
	for _, typ := range sortedKeys(t.DNS) {
		in := "dns." + strings.ToLower(typ)
		if !slices.Contains([]string{"dns.a", "dns.aaaa", "dns.cname", "dns.txt", "dns.mx", "dns.ns", "dns.caa"}, in) {
			vals, _ := stringsOf(t.DNS[typ])
			for _, v := range vals {
				counters["dns"]++
				c.quarantine(tech, "dns", typ+": "+v, "record type "+typ+" is not collected")
			}
			continue
		}
		named("dns", in, map[string]json.RawMessage{typ: t.DNS[typ]}, func(string) rules.Signal { return rules.Signal{} })
	}
	list("certIssuer", "tls.cert.issuer", t.CertIssuer, rules.Signal{})
	list("robots", "asset.file", t.Robots, rules.Signal{Path: "/robots.txt"})
	list("css", "css.rule", t.CSS, rules.Signal{})
	named("probe", "probe.body", t.Probe, func(k string) rules.Signal { return rules.Signal{Path: k} })
	return out
}

// dom converts the list form (selectors that must exist) and the object
// form (selector to exists / text / attributes / properties).
func (c *converter) dom(tech string, raw json.RawMessage, counters map[string]int) []rules.Signal {
	if len(raw) == 0 {
		return nil
	}
	var out []rules.Signal
	add := func(base rules.Signal, pat string) {
		n := counters["dom"]
		counters["dom"]++
		base.ID = "dom-" + strconv.Itoa(n)
		base.In = "html.dom"
		if _, err := cascadia.Compile(base.Select); err != nil {
			c.quarantine(tech, "dom", base.Select, "invalid CSS selector: "+err.Error())
			return
		}
		sigs, reason := c.signal(base, pat)
		if reason != "" {
			c.quarantine(tech, "dom", base.Select+" "+pat, reason)
			return
		}
		out = append(out, sigs...)
	}
	if vals, err := stringsOf(raw); err == nil {
		for _, v := range vals {
			sel, tags, _ := strings.Cut(v, `\;`)
			p := ""
			if tags != "" {
				p = `\;` + tags
			}
			add(rules.Signal{Select: sel}, p)
		}
		return out
	}
	var m map[string]map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		c.quarantine(tech, "dom", "", "unexpected value type")
		return nil
	}
	for _, sel := range sortedKeys(m) {
		spec := m[sel]
		if len(spec) == 0 {
			add(rules.Signal{Select: sel}, "")
			continue
		}
		for _, k := range sortedKeys(spec) {
			switch k {
			case "exists", "text":
				var p string
				if err := json.Unmarshal(spec[k], &p); err != nil {
					counters["dom"]++
					c.quarantine(tech, "dom", sel, "unexpected value type")
					continue
				}
				add(rules.Signal{Select: sel}, p)
			case "attributes":
				var attrs map[string]string
				if err := json.Unmarshal(spec[k], &attrs); err != nil {
					counters["dom"]++
					c.quarantine(tech, "dom", sel, "unexpected value type")
					continue
				}
				for _, a := range sortedKeys(attrs) {
					add(rules.Signal{Select: sel, Attr: a}, attrs[a])
				}
			default:
				counters["dom"]++
				c.quarantine(tech, "dom", sel+" "+k, "dom "+k+" need a browser and are not supported")
			}
		}
	}
	return out
}

// signal turns one pattern into one signal, or two when a ternary version
// is expanded. A non-empty reason means the pattern is quarantined.
func (c *converter) signal(base rules.Signal, raw string) ([]rules.Signal, string) {
	p, err := splitTags(raw)
	if err != nil {
		return nil, err.Error()
	}
	base.Weight = p.weight
	expr := fromJS(p.expr)
	branches, isTernary, err := expandTernary(expr, p.version)
	if err != nil {
		return nil, err.Error()
	}
	if !isTernary {
		branches = []branch{{expr: expr, version: versionTemplate(p.version)}}
	} else {
		c.res.Stats.Ternaries++
	}
	var out []rules.Signal
	for _, b := range branches {
		s := base
		s.ID += b.suffix
		op := setOperator(&s, b.expr)
		s.Version = b.version
		m, err := detect.Compile(&s)
		if err != nil {
			return nil, "compiles with neither RE2 nor the fallback engine: " + err.Error()
		}
		c.res.Stats.Operators[op]++
		if m.UsesFallback() {
			c.res.Stats.Fallback++
		}
		out = append(out, s)
	}
	return out, ""
}

// relations maps implies, requires, excludes and requiresCategory. Only
// technologies that were imported can be referenced.
func (c *converter) relations(r *rules.Rule, name string, t technology, built map[string]*rules.Rule) {
	rel := r.Relations
	if rel == nil {
		rel = &rules.Relations{}
	}
	target := func(fieldName, raw string) (string, *float64, bool) {
		p, err := splitTags(raw)
		if err != nil {
			c.quarantine(name, fieldName, raw, err.Error())
			return "", nil, false
		}
		id := Slug(p.expr)
		if built[id] == nil || id == r.ID {
			c.quarantine(name, fieldName, raw, "technology not imported")
			return "", nil, false
		}
		return id, p.weight, true
	}
	refs := func(fieldName string, raw json.RawMessage) []string {
		vals, err := stringsOf(raw)
		if err != nil {
			c.quarantine(name, fieldName, "", err.Error())
		}
		return vals
	}
	for _, v := range refs("implies", t.Implies) {
		if id, w, ok := target("implies", v); ok && !slices.ContainsFunc(rel.Implies, func(im rules.Implied) bool { return im.ID == id }) {
			rel.Implies = append(rel.Implies, rules.Implied{ID: id, Weight: w})
		}
	}
	for _, v := range refs("requires", t.Requires) {
		if id, _, ok := target("requires", v); ok && !slices.Contains(rel.Requires, id) {
			rel.Requires = append(rel.Requires, id)
		}
	}
	for _, v := range refs("excludes", t.Excludes) {
		if id, _, ok := target("excludes", v); ok && !slices.Contains(rel.Excludes, id) {
			rel.Excludes = append(rel.Excludes, id)
		}
	}
	for _, n := range t.RequiresCategory {
		slug, ok := c.catSlug[n]
		if !ok {
			c.quarantine(name, "requiresCategory", strconv.Itoa(n), "unknown category")
			continue
		}
		if !slices.Contains(rel.RequiresCategory, slug) {
			rel.RequiresCategory = append(rel.RequiresCategory, slug)
		}
	}
	if len(rel.Implies)+len(rel.Requires)+len(rel.Excludes)+len(rel.RequiresCategory) > 0 {
		r.Relations = rel
	}
}

// stringsOf accepts a string or an array of strings.
func stringsOf(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, fmt.Errorf("unexpected value type")
	}
	return many, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Write replaces the rules in outDir with the result and writes
// _quarantine.json there and categories.yaml at catFile. Files are written
// in sorted order with fixed content, so converting the same input twice
// gives identical files.
func Write(res *Result, outDir, catFile string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	old, err := filepath.Glob(filepath.Join(outDir, "*.yaml"))
	if err != nil {
		return err
	}
	for _, f := range old {
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	for _, r := range res.Rules {
		data, err := rules.Format(r)
		if err != nil {
			return fmt.Errorf("%s: %w", r.ID, err)
		}
		if err := os.WriteFile(filepath.Join(outDir, r.ID+".yaml"), data, 0o644); err != nil {
			return err
		}
	}
	q, err := json.MarshalIndent(res.Quarantine, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "_quarantine.json"), append(q, '\n'), 0o644); err != nil {
		return err
	}
	return os.WriteFile(catFile, FormatCategories(res.Categories), 0o644)
}

// FormatCategories writes categories.yaml in slug order.
func FormatCategories(cats rules.Categories) []byte {
	var b strings.Builder
	b.WriteString("schema: " + rules.CategoriesSchema + "\ncategories:\n")
	for _, slug := range sortedKeys(cats) {
		cat := cats[slug]
		fmt.Fprintf(&b, "  %s: {name: %s, wappalyzer: %d}\n", slug, yamlString(cat.Name), cat.Wappalyzer)
	}
	return []byte(b.String())
}

var plainName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 ./-]*$`)

// yamlString single-quotes a name unless it is plainly safe.
func yamlString(s string) string {
	if plainName.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

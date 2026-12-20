// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/report"
	"golang.org/x/net/html"
)

// Priorities of spec §8.2, highest first.
const (
	prioThirdPartyHost = iota
	prioHeader
	prioCookie
	prioGlobal
	prioFragment
	prioOther
)

// Selected is what AI would be sent for one target (spec §8.2): the items
// in priority order, what they cite and what the budget left out.
type Selected struct {
	Items []EvidenceItem
	// Sources maps an item ID to the evidence IDs it stands for: merged
	// duplicates, or the record a fragment was taken from.
	Sources map[string][]string
	// Fragments holds the IDs of items taken from inside a JS bundle.
	Fragments map[string]bool
	Tokens    int
	Dropped   int
}

type candidate struct {
	item     EvidenceItem
	sources  []string
	prio     int
	fragment bool
}

// Select compresses the unexplained evidence and the fragments of the
// target's bundles, HTML comments and error page into items, and keeps
// them in priority order while they fit in budget tokens (spec §8.1,
// §8.2). all is every evidence record of the target.
func Select(unexplained, all []evidence.Evidence, budget int) *Selected {
	red := evidence.NewRedactor(nil)
	var cands []candidate
	seen := map[[2]string]int{}
	add := func(id, in, text string, prio int, fragment bool) {
		// Page text may carry terminal escapes and invisible characters,
		// which neither the LLM nor the dry-run listing should get raw.
		text = report.Truncate(report.Safe(red.Text(neutralize(oneLine(text)))), config.AIValueMaxChars)
		if text == "" {
			return
		}
		key := [2]string{in, text}
		if i, ok := seen[key]; ok {
			cands[i].sources = append(cands[i].sources, sourceOf(id))
			return
		}
		seen[key] = len(cands)
		cands = append(cands, candidate{item: EvidenceItem{ID: id, In: in, Text: text}, sources: []string{sourceOf(id)}, prio: prio, fragment: fragment})
	}
	for _, e := range unexplained {
		text, prio := describe(e)
		add(e.ID, e.In, text, prio, false)
	}
	for _, e := range all {
		var frags []string
		prio, fragment := prioFragment, true
		switch {
		case e.In == "asset.bundle" || e.In == "html.script.inline":
			frags = bundleFragments(e.Value)
		case e.In == "html.raw":
			frags, prio, fragment = htmlComments(e.Value), prioOther, false
		case e.In == "probe.body" && strings.HasPrefix(e.Path, "/buhin-"):
			frags, prio, fragment = []string{pageText(e.Value)}, prioOther, false
		}
		for i, f := range frags {
			add(fmt.Sprintf("%s.%d", e.ID, i+1), e.In, f, prio, fragment)
		}
	}
	slices.SortStableFunc(cands, func(a, b candidate) int { return cmp.Compare(a.prio, b.prio) })

	s := &Selected{Sources: map[string][]string{}, Fragments: map[string]bool{}}
	for _, c := range cands {
		t := EstimateTokens(itemLine(c.item))
		if s.Tokens+t > budget {
			s.Dropped++
			continue
		}
		s.Tokens += t
		s.Items = append(s.Items, c.item)
		s.Sources[c.item.ID] = c.sources
		if c.fragment {
			s.Fragments[c.item.ID] = true
		}
	}
	return s
}

var blockTag = regexp.MustCompile(`(?i)<\s*/?\s*evidence\s*>`)

// neutralize removes what could pass for the evidence block's delimiters,
// so that a value cannot appear to close the block and speak as the prompt.
func neutralize(s string) string {
	return blockTag.ReplaceAllString(s, "[tag]")
}

// sourceOf is the evidence ID behind an item ID: "e12.3" comes from e12.
func sourceOf(id string) string {
	before, _, _ := strings.Cut(id, ".")
	return before
}

// describe turns one unexplained record into the text sent for it and its
// priority. URLs lose their query, which identifies visitors more often
// than technologies.
func describe(e evidence.Evidence) (string, int) {
	switch e.In {
	case "http.header", "probe.header":
		return e.Name + ": " + e.Value, prioHeader
	case "http.cookie":
		return e.Name, prioCookie
	case "js.global":
		return e.Path + " = " + e.Value, prioGlobal
	case "html.meta":
		return e.Name + " = " + e.Value, prioOther
	case "html.script.src", "net.request":
		u := stripQuery(e.Value)
		if e.Scope == evidence.ThirdParty {
			return u, prioThirdPartyHost
		}
		return u, prioOther
	}
	return strings.Join(slices.DeleteFunc([]string{e.Name, e.Path, e.Select, e.Attr, e.Value}, func(s string) bool { return s == "" }), " "), prioOther
}

func stripQuery(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}

// itemLine is how an item appears in the evidence block.
func itemLine(e EvidenceItem) string {
	return e.ID + " | " + e.In + " | " + e.Text + "\n"
}

// EstimateTokens over-estimates the tokens of s at one per three bytes, so
// that the input limit holds for scripts that tokenize densely.
func EstimateTokens(s string) int {
	return (len(s) + 2) / 3
}

// maxFragments bounds the fragments taken from one body of each kind.
const maxFragments = 10

var (
	licenseComment = regexp.MustCompile(`/\*[*!][^*]*(?:\*[^/][^*]*)*\*/`)
	errorLiteral   = regexp.MustCompile(`(?:new [A-Za-z]*Error|console\.(?:error|warn))\(\s*(?:"((?:[^"\\\n]|\\.){8,200})"|'((?:[^'\\\n]|\\.){8,200})'|` + "`" + `([^` + "`" + `\\\n]{8,200})` + "`" + `)`)
	globalProperty = regexp.MustCompile(`\b(?:window|globalThis|self)\.([A-Za-z_$][\w$]{3,})|\b(__[A-Za-z][\w$]{2,})\b`)
	htmlComment    = regexp.MustCompile(`(?s)<!--(.*?)-->`)
)

// bundleFragments extracts the parts of a JS body that name what built
// it: license comments, error message literals and global property names
// (spec §8.1). The body itself is never sent.
func bundleFragments(js string) []string {
	var out []string
	keep := func(matches []string) {
		n := 0
		for _, m := range matches {
			if m = strings.TrimSpace(m); m != "" && !slices.Contains(out, m) && n < maxFragments {
				out = append(out, m)
				n++
			}
		}
	}
	var licenses []string
	for _, c := range licenseComment.FindAllString(js, -1) {
		if strings.HasPrefix(c, "/*!") || strings.Contains(c, "@license") {
			licenses = append(licenses, strings.Trim(c, "/*! \n"))
		}
	}
	keep(licenses)
	var errs []string
	for _, m := range errorLiteral.FindAllStringSubmatch(js, -1) {
		errs = append(errs, m[1]+m[2]+m[3])
	}
	keep(errs)
	var props []string
	for _, m := range globalProperty.FindAllStringSubmatch(js, -1) {
		props = append(props, m[1]+m[2])
	}
	keep(props)
	return out
}

// htmlComments returns the comments of an HTML source, without
// conditional comments for old Internet Explorer.
func htmlComments(src string) []string {
	var out []string
	for _, m := range htmlComment.FindAllStringSubmatch(src, -1) {
		c := strings.TrimSpace(m[1])
		if c == "" || strings.HasPrefix(c, "[if") || strings.HasPrefix(c, "<![endif]") || slices.Contains(out, c) {
			continue
		}
		if out = append(out, c); len(out) == maxFragments {
			break
		}
	}
	return out
}

// pageText is the visible text of an HTML page, or the body itself when
// it does not parse.
func pageText(src string) string {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return src
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return b.String()
}

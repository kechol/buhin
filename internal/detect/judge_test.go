// SPDX-License-Identifier: GPL-3.0-only

package detect

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/rules"
)

// rule builds a rule from compact signal lines and relations.
func rule(t *testing.T, id string, signals []string, extra string) *rules.Rule {
	t.Helper()
	y := fmt.Sprintf("schema: buhin.rule/v1\nid: %s\nname: %s\ncategories: [cms]\ndetect:\n  any:\n", id, strings.ToUpper(id))
	for _, s := range signals {
		y += "    - " + s + "\n"
	}
	y += extra + "provenance: {origin: own, license: GPL-3.0}\n"
	return parse(t, y)
}

func judge(t *testing.T, rs []*rules.Rule, items ...evidence.Evidence) *Judgment {
	t.Helper()
	e := NewEngine(rs)
	if w := e.Warnings(); len(w) > 0 {
		t.Fatal(w)
	}
	ev := evidence.Finalize(items, evidence.NewRedactor(nil))
	j := e.Judge(ev, defaultModes)
	j.Unexplain(ev)
	return j
}

func find(j *Judgment, id string) *Detection {
	for i := range j.Technologies {
		if j.Technologies[i].ID == id {
			return &j.Technologies[i]
		}
	}
	return nil
}

func TestConfidenceCombination(t *testing.T) {
	cases := []struct {
		name    string
		signals []string
		items   []evidence.Evidence
		want    float64
	}{
		{"different selectors", []string{
			"{id: a, in: html.script.src, contains: 'x.js', weight: 0.7}",
			"{id: b, in: html.meta, name: generator, prefix: 'X', weight: 0.9}",
		}, []evidence.Evidence{ev("html.script.src", "", "/x.js"), ev("html.meta", "generator", "X 1")}, 0.97},
		{"same selector decays", []string{
			"{id: a, in: html.script.src, contains: 'x.js', weight: 0.7}",
			"{id: b, in: html.script.src, contains: 'y.js', weight: 0.9}",
		}, []evidence.Evidence{ev("html.script.src", "", "/x.js"), ev("html.script.src", "", "/y.js")}, 0.935},
		{"default weights", []string{
			"{id: a, in: html.meta, name: generator, prefix: 'X'}",
			"{id: b, in: http.header, name: x-x, exists: true}",
		}, []evidence.Evidence{ev("html.meta", "generator", "X"), ev("http.header", "x-x", "1")}, 0.97},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			j := judge(t, []*rules.Rule{rule(t, "x", c.signals, "")}, c.items...)
			if d := find(j, "x"); d == nil || d.Confidence != c.want {
				t.Fatalf("got %+v, want %v", d, c.want)
			}
		})
	}
}

func TestVersionAndCPE(t *testing.T) {
	r := rule(t, "x", []string{
		"{id: low, in: html.script.src, regex: 'x-(\\d+)\\.js', version: '$1', weight: 0.5}",
		"{id: high, in: html.meta, name: generator, regex: 'X ([\\d.]+)', version: '$1', weight: 0.9}",
		"{id: same, in: http.header, name: x-v, regex: '([\\d.]+)', version: '$1', weight: 0.9}",
	}, "meta: {cpe: 'cpe:2.3:a:x:x'}\n")
	j := judge(t, []*rules.Rule{r},
		ev("html.script.src", "", "/x-3.js"), ev("html.meta", "generator", "X 2.1"), ev("http.header", "x-v", "2.1.4"))
	d := find(j, "x")
	if d.Version != "2.1.4" || d.CPE != "cpe:2.3:a:x:x:2.1.4" {
		t.Fatalf("version %q cpe %q", d.Version, d.CPE)
	}
}

func TestImpliesAndCycles(t *testing.T) {
	a := rule(t, "a", []string{"{id: s, in: html.meta, name: generator, prefix: 'A', weight: 0.8}"},
		"relations: {implies: [{id: b, weight: 0.5}]}\n")
	b := rule(t, "b", []string{"{id: s, in: html.meta, name: generator, prefix: 'B'}"},
		"relations: {implies: [{id: a}, {id: c}]}\n")
	c := rule(t, "c", []string{"{id: s, in: html.meta, name: generator, prefix: 'C'}"}, "")
	j := judge(t, []*rules.Rule{a, b, c}, ev("html.meta", "generator", "A"))
	db, dc := find(j, "b"), find(j, "c")
	if db == nil || db.Confidence != 0.4 || db.Source != SourceImplied || db.Refs[0].Rule != "implied-by:a" {
		t.Fatalf("b: %+v", db)
	}
	if dc == nil || dc.Confidence != 0.4 {
		t.Fatalf("c: %+v", dc)
	}
	if da := find(j, "a"); da.Confidence != 0.8 {
		t.Fatalf("cycle changed a: %+v", da)
	}
}

func TestExcludes(t *testing.T) {
	a := rule(t, "a", []string{"{id: s, in: html.meta, name: generator, prefix: 'A', weight: 0.9}"},
		"relations: {excludes: [b]}\n")
	b := rule(t, "b", []string{"{id: s, in: html.script.src, contains: 'b.js', weight: 0.7}"}, "")
	j := judge(t, []*rules.Rule{a, b}, ev("html.meta", "generator", "A"), ev("html.script.src", "", "/b.js"))
	if find(j, "b") != nil || len(j.Suppressed) != 1 || j.Suppressed[0].ID != "b" || j.Suppressed[0].Reason != "excluded-by:a" {
		t.Fatalf("technologies %+v suppressed %+v", j.Technologies, j.Suppressed)
	}
}

func TestRequiresSecondPass(t *testing.T) {
	parent := rule(t, "parent", []string{"{id: s, in: html.meta, name: generator, prefix: 'P', weight: 0.6}"}, "")
	child := rule(t, "child", []string{"{id: s, in: html.script.src, contains: 'plugin.js'}"},
		"relations: {requires: [parent]}\n")
	cat := rule(t, "bycat", []string{"{id: s, in: html.script.src, contains: 'plugin.js'}"},
		"relations: {requires_category: [cms]}\n")
	j := judge(t, []*rules.Rule{parent, child, cat}, ev("html.meta", "generator", "P"), ev("html.script.src", "", "/plugin.js"))
	if find(j, "child") == nil || find(j, "bycat") == nil {
		t.Fatalf("second pass missing: %+v", j.Technologies)
	}
	j = judge(t, []*rules.Rule{parent, child}, ev("html.script.src", "", "/plugin.js"))
	if find(j, "child") != nil {
		t.Fatal("child detected without its parent")
	}
}

func TestUnexplained(t *testing.T) {
	r := rule(t, "x", []string{"{id: s, in: html.script.src, contains: 'x.js'}"}, "")
	j := judge(t, []*rules.Rule{r},
		ev("html.script.src", "", "/x.js"),
		ev("html.script.src", "", "https://widget.chat.example/loader.js"),
		ev("http.header", "date", "today"),
		ev("http.header", "x-edge-region", "nrt"),
		ev("html.raw", "", "<html>"),
	)
	var got []string
	for _, u := range j.Unexplained {
		got = append(got, u.In+":"+u.Value)
	}
	want := "html.script.src:https://widget.chat.example/loader.js,http.header:nrt"
	if strings.Join(got, ",") != want {
		t.Fatalf("unexplained %v, want %s", got, want)
	}
}

func TestBand(t *testing.T) {
	for c, want := range map[float64]string{0.95: "confirmed", 0.9: "confirmed", 0.6: "likely", 0.45: "possible", 0.2: ""} {
		if Band(c) != want {
			t.Errorf("Band(%v) = %q, want %q", c, Band(c), want)
		}
	}
}

func TestImpliedScopeAlongChains(t *testing.T) {
	// first -> zzz -> aaa: aaa sorts before zzz, which implies it.
	first := rule(t, "first", []string{"{id: s, in: html.meta, name: generator, prefix: 'F'}"}, "relations: {implies: [{id: zzz}]}\n")
	zzz := rule(t, "zzz", []string{"{id: s, in: html.meta, name: generator, prefix: 'Z'}"}, "relations: {implies: [{id: aaa}]}\n")
	aaa := rule(t, "aaa", []string{"{id: s, in: html.meta, name: generator, prefix: 'X'}"}, "")
	e := ev("html.meta", "generator", "F")
	e.Scope = evidence.FirstParty
	j := judge(t, []*rules.Rule{first, zzz, aaa}, e)
	for _, id := range []string{"first", "zzz", "aaa"} {
		if d := find(j, id); d == nil || d.Scope != evidence.FirstParty {
			t.Errorf("%s: %+v", id, d)
		}
	}
}

func TestIdentifiers(t *testing.T) {
	gtm := rule(t, "gtm", []string{
		"{id: src, in: html.script.src, regex: 'gtm\\.js\\?id=(GTM-[A-Z0-9]+)', case: true, identifier: {type: gtm, value: '$1'}}",
		"{id: raw, in: html.raw, regex: 'ns\\.html\\?id=(GTM-[A-Z0-9]+)', case: true, weight: 0, identifier: {type: gtm, value: '$1'}}",
	}, "")
	hidden := rule(t, "hidden", []string{
		"{id: src, in: html.script.src, regex: 'hidden\\.js\\?id=(H-[0-9]+)', identifier: {type: hidden, value: '$1'}}",
	}, "  none:\n    - {id: off, in: html.meta, name: generator, exists: true}\n")
	j := judge(t, []*rules.Rule{gtm, hidden},
		ev("html.script.src", "", "https://www.googletagmanager.com/gtm.js?id=GTM-ABC123"),
		ev("html.raw", "", `<iframe src="https://www.googletagmanager.com/ns.html?id=GTM-ABC123"></iframe>`),
		ev("html.script.src", "", "https://cdn.example/hidden.js?id=H-1"),
		ev("html.meta", "generator", "x"),
	)
	if len(j.Identifiers) != 1 {
		t.Fatalf("identifiers = %+v, want one merged gtm entry and none from the suppressed rule", j.Identifiers)
	}
	x := j.Identifiers[0]
	if x.Type != "gtm" || x.Value != "GTM-ABC123" || len(x.Evidence) != 2 {
		t.Errorf("identifier = %+v", x)
	}
}

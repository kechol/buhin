// SPDX-License-Identifier: GPL-3.0-only

package detect

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/rules"
)

func TestAhoCorasick(t *testing.T) {
	pats := []string{"he", "she", "his", "hers", "/_next/static/"}
	ac := newAhoCorasick(pats)
	var got []string
	ac.find("ushers and /_next/static/x", func(p int32) { got = append(got, pats[p]) })
	slices.Sort(got)
	if want := []string{"/_next/static/", "he", "hers", "she"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func parse(t *testing.T, y string) *rules.Rule {
	t.Helper()
	r, err := rules.ParseYAML("test.yaml", []byte(y))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const nextRule = `schema: buhin.rule/v1
id: next-js
name: Next.js
categories: [javascript-framework]
detect:
  any:
    - {id: static-path, in: html.script.src, contains: '/_next/static/', weight: 0.7}
    - {id: powered-by, in: http.header, name: x-powered-by, regex: '^Next\.js(?: (\d[\d.]*))?', version: '$1', weight: 0.8}
    - {id: runtime-version, in: js.global, path: next.version, exists: true, version: '$value', weight: 0.9}
    - id: image-and-media
      weight: 0.6
      all:
        - {in: html.dom, select: 'img[srcset*="/_next/image"]', exists: true}
        - {in: html.dom, select: 'link[href*="/_next/static/media/"]', exists: true}
  none:
    - {id: not-gatsby, in: html.meta, name: generator, prefix: 'Gatsby'}
provenance: {origin: own, license: GPL-3.0}
`

func ev(in, name, value string) evidence.Evidence {
	return evidence.Evidence{In: in, Name: name, Value: value, Mode: SelectorMode[in]}
}

var defaultModes = map[evidence.Mode]bool{evidence.Passive: true, evidence.Assets: true}

func all(*rules.Rule) bool { return true }

func TestMatchIsDeterministic(t *testing.T) {
	e := NewEngine([]*rules.Rule{parse(t, nextRule)})
	items := []evidence.Evidence{
		ev("html.script.src", "", "/_next/static/chunks/a.js"),
		ev("html.script.src", "", "/_next/static/chunks/b.js"),
		ev("http.header", "x-powered-by", "Next.js 14.2.5"),
		{In: "html.dom", Select: `img[srcset*="/_next/image"]`, Value: "", Mode: evidence.Passive},
		{In: "html.dom", Select: `link[href*="/_next/static/media/"]`, Value: "", Mode: evidence.Passive},
		ev("http.header", "server", "nginx"),
	}
	items = evidence.Finalize(items, evidence.NewRedactor(nil))
	got := e.Match(items, defaultModes, all)
	if len(got.Rules) != 1 {
		t.Fatalf("rules: %+v", got.Rules)
	}
	rm := got.Rules[0]
	var ids []string
	for _, h := range rm.Hits {
		ids = append(ids, fmt.Sprintf("%s:%s:%s", h.Signal, strings.Join(h.Evidence, ","), h.Version))
	}
	want := []string{"static-path:e3,e4:", "powered-by:e6:14.2.5", "image-and-media:e1,e2:"}
	if !slices.Equal(ids, want) {
		t.Fatalf("hits %v, want %v", ids, want)
	}
	if !slices.Equal(rm.Unevaluated, []string{"runtime-version"}) {
		t.Errorf("unevaluated %v", rm.Unevaluated)
	}
	if rm.Suppressed != nil {
		t.Errorf("suppressed: %+v", rm.Suppressed)
	}
	if got.Matched["e5"] {
		t.Error("server header marked as matched")
	}
	again := e.Match(items, defaultModes, all)
	if !reflect.DeepEqual(got, again) {
		t.Error("second run differs")
	}
}

func TestAllGroupNeedsEverySignal(t *testing.T) {
	e := NewEngine([]*rules.Rule{parse(t, nextRule)})
	items := evidence.Finalize([]evidence.Evidence{
		{In: "html.dom", Select: `img[srcset*="/_next/image"]`, Mode: evidence.Passive},
	}, evidence.NewRedactor(nil))
	if got := e.Match(items, defaultModes, all); len(got.Rules) != 0 {
		t.Fatalf("half a group matched: %+v", got.Rules)
	}
}

func TestNoneSuppresses(t *testing.T) {
	e := NewEngine([]*rules.Rule{parse(t, nextRule)})
	items := evidence.Finalize([]evidence.Evidence{
		ev("html.script.src", "", "/_next/static/a.js"),
		ev("html.meta", "generator", "Gatsby 5.0"),
	}, evidence.NewRedactor(nil))
	got := e.Match(items, defaultModes, all)
	if len(got.Rules) != 1 || got.Rules[0].Suppressed == nil || got.Rules[0].Suppressed.Signal != "not-gatsby" {
		t.Fatalf("not suppressed: %+v", got.Rules)
	}
}

func TestUnevaluatedNoneDoesNotSuppress(t *testing.T) {
	r := parse(t, strings.Replace(nextRule, "{id: not-gatsby, in: html.meta, name: generator, prefix: 'Gatsby'}",
		"{id: not-gatsby, in: js.global, path: ___gatsby, exists: true}", 1))
	e := NewEngine([]*rules.Rule{r})
	items := evidence.Finalize([]evidence.Evidence{ev("html.script.src", "", "/_next/static/a.js")}, evidence.NewRedactor(nil))
	got := e.Match(items, defaultModes, all)
	if len(got.Rules) != 1 || got.Rules[0].Suppressed != nil {
		t.Fatalf("got %+v", got.Rules)
	}
	if !slices.Contains(got.Rules[0].Unevaluated, "not-gatsby") {
		t.Errorf("unevaluated %v", got.Rules[0].Unevaluated)
	}
}

func TestIncludeFilterAndQueries(t *testing.T) {
	e := NewEngine([]*rules.Rule{parse(t, nextRule)})
	items := evidence.Finalize([]evidence.Evidence{ev("html.script.src", "", "/_next/static/a.js")}, evidence.NewRedactor(nil))
	if got := e.Match(items, defaultModes, func(*rules.Rule) bool { return false }); len(got.Rules) != 0 {
		t.Fatal("excluded rule matched")
	}
	if q := e.DOMQueries(); len(q) != 2 || q[0][0] != `img[srcset*="/_next/image"]` {
		t.Errorf("DOMQueries %v", q)
	}
	if g := e.GlobalPaths(); !slices.Equal(g, []string{"next.version"}) {
		t.Errorf("GlobalPaths %v", g)
	}
}

func TestProbePaths(t *testing.T) {
	rs := []*rules.Rule{
		rule(t, "magento", []string{
			"{id: cookie, in: http.cookie, name: frontend, exists: true}",
			"{id: probe-0, in: probe.body, path: /magento_version, contains: magento}",
		}, ""),
		rule(t, "sitecore", []string{
			"{id: header, in: http.header, name: x-sitecore, exists: true}",
			"{id: probe-0, in: probe.body, path: /layouts/System/VisitorIdentification.aspx, contains: sc_Contact}",
		}, ""),
		rule(t, "probe-only", []string{"{id: probe-0, in: probe.header, name: server, path: /status, exists: true}"}, ""),
		rule(t, "needs-php", []string{
			"{id: cookie, in: http.cookie, name: frontend, exists: true}",
			"{id: probe-0, in: probe.body, path: /needs, exists: true}",
		}, "relations: {requires: [php]}\n"),
	}
	e := NewEngine(rs)
	got := e.ProbePaths([]evidence.Evidence{ev("http.cookie", "frontend", "x")})
	if !slices.Equal(got, []string{"/magento_version"}) {
		t.Fatalf("ProbePaths = %v, want only the first-pass rule whose other signal matched", got)
	}
	if got := e.ProbePaths(nil); len(got) != 0 {
		t.Fatalf("ProbePaths without matches = %v", got)
	}
}

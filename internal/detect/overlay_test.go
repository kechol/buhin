// SPDX-License-Identifier: GPL-3.0-only

package detect

import (
	"testing"

	"github.com/kechol/buhin/internal/rules"
)

func TestPatchedRuleMatching(t *testing.T) {
	base := rule(t, "wordpress", []string{
		"{id: html-3, in: html.raw, contains: 'wp-content'}",
		"{id: meta-0, in: html.meta, name: generator, prefix: 'WordPress'}",
	}, "")
	patch := parse(t, `schema: buhin.rule/v1
id: wordpress
patch:
  disable: [html-3]
  add:
    - {id: rest-api, in: http.header, name: link, contains: 'api.w.org'}
`)
	patched, err := rules.Overlay([]*rules.Rule{base}, []*rules.Rule{patch})
	if err != nil {
		t.Fatal(err)
	}
	if d := find(judge(t, patched, ev("html.raw", "", "<link href=/wp-content/x.css>")), "wordpress"); d != nil {
		t.Fatalf("disabled signal matched: %+v", d)
	}
	if d := find(judge(t, patched, ev("http.header", "link", `<https://example.com/wp-json/>; rel="https://api.w.org/"`)), "wordpress"); d == nil {
		t.Fatal("added signal did not match")
	}
	user := rule(t, "wordpress", []string{"{id: own, in: html.text, contains: 'proudly powered'}"}, "")
	replaced, _ := rules.Overlay([]*rules.Rule{base}, nil, []*rules.Rule{user})
	j := judge(t, replaced, ev("html.meta", "generator", "WordPress 6.4"), ev("html.text", "", "Proudly powered by WordPress"))
	if d := find(j, "wordpress"); d == nil || len(d.Refs) != 1 {
		t.Fatalf("user rule did not replace the rule: %+v", d)
	}
}

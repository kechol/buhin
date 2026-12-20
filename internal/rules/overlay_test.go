// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"strings"
	"testing"
)

func mustParse(t *testing.T, src string) *Rule {
	t.Helper()
	r, err := ParseYAML("test.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const baseWordPress = `schema: buhin.rule/v1
id: wordpress
name: WordPress
categories: [cms]
detect:
  any:
    - {id: html-3, in: html.raw, contains: 'wp-content'}
    - {id: meta-0, in: html.meta, name: generator, prefix: 'WordPress'}
provenance: {origin: imported, license: GPL-3.0}
`

func TestOverlayPatch(t *testing.T) {
	base := mustParse(t, baseWordPress)
	patch := mustParse(t, `schema: buhin.rule/v1
id: wordpress
patch:
  disable: [html-3]
  add:
    - {id: rest-api-link, in: html.dom, select: 'link[rel="https://api.w.org/"]', exists: true}
  set:
    meta: {website: https://wordpress.org}
`)
	out, err := Overlay([]*Rule{base}, []*Rule{patch})
	if err != nil {
		t.Fatal(err)
	}
	r := out[0]
	var ids []string
	for _, s := range r.Detect.Any {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "meta-0,rest-api-link" || r.Meta.Website != "https://wordpress.org" || r.Name != "WordPress" {
		t.Fatalf("patched rule: %v %+v", ids, r.Meta)
	}
	if len(base.Detect.Any) != 2 || base.Meta != nil {
		t.Fatal("Overlay modified its input")
	}
}

func TestOverlayReplaceAndErrors(t *testing.T) {
	base := mustParse(t, baseWordPress)
	user := mustParse(t, strings.Replace(baseWordPress, "name: WordPress", "name: My WordPress", 1))
	out, err := Overlay([]*Rule{base}, nil, []*Rule{user})
	if err != nil || out[0].Name != "My WordPress" {
		t.Fatalf("replace: %v %v", err, out[0].Name)
	}
	bad := mustParse(t, "schema: buhin.rule/v1\nid: wordpress\npatch:\n  disable: [html-9]\n")
	orphan := mustParse(t, "schema: buhin.rule/v1\nid: joomla\npatch:\n  disable: [html-1]\n")
	out, err = Overlay([]*Rule{base}, []*Rule{bad, orphan})
	if err == nil || !strings.Contains(err.Error(), `disable: no signal "html-9"`) || !strings.Contains(err.Error(), "patch joomla: no rule") {
		t.Fatalf("errors: %v", err)
	}
	if len(out) != 1 || len(out[0].Detect.Any) != 2 {
		t.Fatal("a failed patch changed the rule")
	}
}

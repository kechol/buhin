// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/evidence"
	"golang.org/x/net/html"
)

func TestDOMEvidence(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><head>
<script id="__NEXT_DATA__" type="application/json">{"page":"/"}</script>
<link rel="stylesheet" href="/_next/static/media/a.woff2"></head>
<body><img srcset="/_next/image?w=1 1x"><img src="plain.png"><p>Hello   <b>world</b></p></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	queries := [][2]string{
		{"script#__NEXT_DATA__", ""},
		{"img", "srcset"},
		{"p", ""},
		{"div[", ""},
	}
	got, warnings := DOMEvidence(doc, queries, "https://example.com/", evidence.FirstParty, evidence.Passive)
	want := map[string]string{
		"script#__NEXT_DATA__": `{"page":"/"}`,
		"img":                  "/_next/image?w=1 1x",
		"p":                    "Hello world",
	}
	if len(got) != 3 {
		t.Fatalf("got %d evidence: %+v", len(got), got)
	}
	for _, e := range got {
		if want[e.Select] != e.Value || e.In != "html.dom" {
			t.Errorf("%s: value %q, want %q", e.Select, e.Value, want[e.Select])
		}
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "div[") {
		t.Errorf("warnings %v", warnings)
	}
}

func TestMayMatch(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<html><body><div id="app" class="a b" data-v="1"><p>x</p></div></body></html>`))
	present := names(doc)
	for sel, want := range map[string]bool{
		"div":                  true,
		"DIV > p":              true,
		"#app .b":              true,
		"[data-v]":             true,
		"[ data-v = 1 ]":       true,
		"div[data-v=1] p":      true,
		"p:first-child":        true,
		"span":                 false,
		"#root":                false,
		".c":                   false,
		"[data-reactroot]":     false,
		"div > span.a":         false,
		"span, div":            true,
		"span, #root":          false,
		"#root,div":            true,
		`a[href*='x]y'] > p`:   false,
		`div[data-v='1'] p`:    true,
		"div:not(.c)":          true,
		`[content*="x y"]`:     false,
		"meta[name=generator]": false,
	} {
		if got := mayMatch(sel, present); got != want {
			t.Errorf("mayMatch(%q) = %v, want %v", sel, got, want)
		}
	}
}

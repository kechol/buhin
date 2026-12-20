// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"slices"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/evidence"
)

const page = `<!doctype html><html><head>
<meta charset="utf-8">
<meta name="Generator" content="WordPress 6.4.2">
<meta property="og:type" content="website">
<base href="https://www.example.com/blog/">
<link rel="stylesheet" href="/wp-content/themes/x/style.css">
<link rel="shortcut icon" href="favicon.ico">
<script src="/_next/static/chunks/main.js"></script>
<script src="https://widget.chat.example/v2/loader.js"></script>
<script>window.__NEXT_DATA__ = {};</script>
<style>body{color:red}</style>
</head><body><h1>Hello</h1><p>World   text</p><script src="javascript:alert(1)"></script></body></html>`

func TestParseHTML(t *testing.T) {
	p := ParseHTML([]byte(page), "text/html; charset=utf-8", "https://www.example.com/", "example.com")
	got := map[string][]string{}
	scopes := map[string]evidence.Scope{}
	for _, e := range p.Evidence {
		key := e.In
		if e.Name != "" {
			key += ":" + e.Name
		}
		got[key] = append(got[key], e.Value)
		scopes[e.Value] = e.Scope
	}
	check := func(key string, want ...string) {
		t.Helper()
		if !slices.Equal(got[key], want) {
			t.Errorf("%s = %q, want %q", key, got[key], want)
		}
	}
	check("html.meta:generator", "WordPress 6.4.2")
	check("html.meta:og:type", "website")
	check("html.script.src", "https://www.example.com/_next/static/chunks/main.js", "https://widget.chat.example/v2/loader.js")
	check("html.script.inline", "window.__NEXT_DATA__ = {};")
	check("html.text", "Hello World text")
	if len(got["html.raw"]) != 1 || !strings.Contains(got["html.raw"][0], "<h1>Hello</h1>") {
		t.Errorf("html.raw missing")
	}
	if scopes["https://widget.chat.example/v2/loader.js"] != evidence.ThirdParty || scopes["https://www.example.com/_next/static/chunks/main.js"] != evidence.FirstParty {
		t.Errorf("scopes %v", scopes)
	}
	if !slices.Equal(p.Styles, []string{"https://www.example.com/wp-content/themes/x/style.css"}) {
		t.Errorf("styles %v", p.Styles)
	}
	if !slices.Equal(p.Icons, []string{"https://www.example.com/blog/favicon.ico"}) {
		t.Errorf("icons %v", p.Icons)
	}
}

func TestParseHTMLDecodesCharset(t *testing.T) {
	body := []byte("<html><head><meta name=\"generator\" content=\"caf\xe9\"></head></html>")
	p := ParseHTML(body, "text/html; charset=iso-8859-1", "https://example.com/", "example.com")
	for _, e := range p.Evidence {
		if e.In == "html.meta" && e.Value != "café" {
			t.Fatalf("value %q", e.Value)
		}
	}
}

func FuzzParseHTML(f *testing.F) {
	f.Add([]byte(page))
	f.Add([]byte("<html><script src=//x></script><base href=::>"))
	f.Add([]byte("<meta name=a content=b><link rel=icon href=\x00>"))
	f.Fuzz(func(t *testing.T, body []byte) {
		p := ParseHTML(body, "text/html", "https://example.com/a/", "example.com")
		if p == nil || p.Doc == nil {
			t.Fatal("nil page")
		}
		DOMEvidence(p.Doc, [][2]string{{"script", "src"}, {"div p", ""}}, "https://example.com/", evidence.FirstParty, evidence.Passive)
	})
}

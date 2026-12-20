// SPDX-License-Identifier: GPL-3.0-only

package detect

import (
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/rules"
)

func ptr[T any](v T) *T { return &v }

func TestOperators(t *testing.T) {
	cases := []struct {
		name    string
		sig     rules.Signal
		value   string
		ok      bool
		version string
	}{
		{"exists", rules.Signal{Exists: true}, "anything", true, ""},
		{"exists value", rules.Signal{Exists: true, Version: "$value"}, "14.2.5", true, "14.2.5"},
		{"equals folds case", rules.Signal{Equals: ptr("Nginx")}, "nginx", true, ""},
		{"equals case-sensitive", rules.Signal{Equals: ptr("Nginx"), Case: true}, "nginx", false, ""},
		{"equals is exact", rules.Signal{Equals: ptr("nginx")}, "nginx/1.25", false, ""},
		{"one_of", rules.Signal{OneOf: []string{"a", "B"}}, "b", true, ""},
		{"one_of version_map", rules.Signal{OneOf: []string{"-123", "456"}, VersionMap: map[string]string{"456": "2.0"}}, "456", true, "2.0"},
		{"one_of miss", rules.Signal{OneOf: []string{"a"}}, "c", false, ""},
		{"prefix", rules.Signal{Prefix: "Gatsby"}, "gatsby 5.1", true, ""},
		{"prefix miss", rules.Signal{Prefix: "Gatsby"}, "not gatsby", false, ""},
		{"suffix", rules.Signal{Suffix: ".JS"}, "/app.js", true, ""},
		{"contains", rules.Signal{Contains: "/_next/static/"}, "/_NEXT/static/chunks/main.js", true, ""},
		{"contains case-sensitive", rules.Signal{Contains: "/_next/", Case: true}, "/_NEXT/x", false, ""},
		{"regex capture", rules.Signal{Regex: `^Next\.js(?: (\d[\d.]*))?`, Version: "$1"}, "Next.js 14.2.5", true, "14.2.5"},
		{"regex no capture", rules.Signal{Regex: `^Next\.js(?: (\d[\d.]*))?`, Version: "$1"}, "next.js", true, ""},
		{"regex template", rules.Signal{Regex: `v(\d+)_(\d+)`, Version: "$1.$2"}, "lib-v3_1", true, "3.1"},
		{"regex fixed version", rules.Signal{Regex: `app-router`, Version: "13"}, "uses app-router", true, "13"},
		{"regex case-sensitive", rules.Signal{Regex: `^Next`, Case: true}, "next", false, ""},
		{"lookahead uses fallback", rules.Signal{Regex: `jquery(?!-ui)[.-]?(\d[\d.]*)?\.js`, Version: "$1"}, "/jquery-3.7.1.js", true, "3.7.1"},
		{"lookahead excludes", rules.Signal{Regex: `jquery(?!-ui)`}, "/jquery-ui.js", false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := Compile(&c.sig)
			if err != nil {
				t.Fatal(err)
			}
			r := m.Match(c.value, strings.ToLower(c.value))
			if r.OK != c.ok || r.Version != c.version || r.Warning != "" {
				t.Fatalf("got %+v, want ok=%v version=%q", r, c.ok, c.version)
			}
		})
	}
}

func TestFallbackRouting(t *testing.T) {
	m, err := Compile(&rules.Signal{Regex: `foo(?=bar)`})
	if err != nil {
		t.Fatal(err)
	}
	if !m.UsesFallback() {
		t.Fatal("lookahead is not routed to the fallback engine")
	}
	m, _ = Compile(&rules.Signal{Regex: `foo\d+`})
	if m.UsesFallback() {
		t.Fatal("RE2 pattern routed to the fallback engine")
	}
	if _, err := Compile(&rules.Signal{Regex: `(`}); err == nil {
		t.Fatal("invalid pattern compiled")
	}
}

func TestFallbackTimeoutIsNoMatchWithWarning(t *testing.T) {
	m, err := Compile(&rules.Signal{Regex: `^(a+)+(?=b)$`})
	if err != nil {
		t.Fatal(err)
	}
	v := strings.Repeat("a", 40) + "c"
	r := m.Match(v, v)
	if r.OK || !strings.Contains(r.Warning, "timeout") {
		t.Fatalf("got %+v, want no match with a timeout warning", r)
	}
	big := strings.Repeat("a", 1<<20+1)
	if r := m.Match(big, big); r.OK || !strings.Contains(r.Warning, "exceeds") {
		t.Fatalf("got %+v, want no match with an input-length warning", r)
	}
}

func TestRequiredLiteral(t *testing.T) {
	cases := map[string]string{
		`^Next\.js(?: (\d[\d.]*))?`:  "next.js",
		`/_next/static/`:             "/_next/static/",
		`(?:wp-content|wp-includes)`: "wp-",
		`ab(cdef)+g`:                 "cdef",
		`x?`:                         "",
	}
	for p, want := range cases {
		if got := RequiredLiteral(p); got != want {
			t.Errorf("RequiredLiteral(%q) = %q, want %q", p, got, want)
		}
	}
}

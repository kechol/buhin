// SPDX-License-Identifier: GPL-3.0-only

package wappalyzer

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/rules"
)

func convertFixture(t *testing.T) (*Result, string) {
	t.Helper()
	res, err := Convert("testdata", "0123abc")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "imported")
	if err := Write(res, out, filepath.Join(dir, "categories.yaml")); err != nil {
		t.Fatal(err)
	}
	return res, dir
}

func TestConvert(t *testing.T) {
	res, dir := convertFixture(t)
	cats, err := rules.LoadCategories(filepath.Join(dir, "categories.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := rules.LoadDir(filepath.Join(dir, "imported"), cats)
	if err != nil {
		t.Fatalf("converted rules do not load: %v", err)
	}
	if len(loaded) != 2 || loaded[0].ID != "acme-cms" || loaded[1].ID != "php" {
		t.Fatalf("rules %v", ids(loaded))
	}
	acme := loaded[0]
	got := map[string]string{}
	for _, s := range acme.Detect.Any {
		got[s.ID] = describe(s)
	}
	want := map[string]string{
		"headers-0":        "http.header name=x-acme exists",
		"headers-1":        "http.header name=x-powered-by regex=^Acme CMS ([\\d.]+) version=$1",
		"cookies-0":        "http.cookie name=acme_session exists weight=0.5",
		"meta-0":           "html.meta name=generator equals=Acme",
		"scriptSrc-0":      "html.script.src contains=/acme.js",
		"scriptSrc-1-if":   "html.script.src regex=acme-(pro)\\.js version=Pro",
		"scriptSrc-1-else": "html.script.src contains=acme-.js version=Free",
		"scriptSrc-2":      "html.script.src regex=APC\\b",
		"dom-0":            "html.dom select=div#acme exists",
		"dns-1":            "dns.txt contains=acme-verification=",
		"html-0":           "html.raw contains=<div class=\"acme\">",
		"dom-2":            "html.dom select=#y exists",
		"dom-3":            "html.dom select=#y contains=Acme",
		"dom-4":            "html.dom select=a[href*='acme'] attr=href regex=acme\\.example/(\\d+) version=$1",
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s = %q, want %q", id, got[id], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("signals %v", got)
	}
	if acme.Name != "Acme CMS" || acme.Meta.Website != "https://acme.example" || acme.Meta.CPE == "" {
		t.Errorf("name/meta %q %+v", acme.Name, acme.Meta)
	}
	if acme.Relations == nil || len(acme.Relations.Implies) != 1 || acme.Relations.Implies[0].ID != "php" || *acme.Relations.Implies[0].Weight != 0.8 {
		t.Errorf("relations %+v", acme.Relations)
	}
	if acme.Provenance.Origin != rules.OriginImported || acme.Provenance.Source.Commit != "0123abc" {
		t.Errorf("provenance %+v", acme.Provenance)
	}
	var reasons []string
	for _, q := range res.Quarantine {
		reasons = append(reasons, q.Technology+"/"+q.Field+": "+q.Reason)
	}
	for _, r := range []string{
		"Acme CMS/dns: record type SOA is not collected",
		"Acme CMS/implies: technology not imported",
		"Acme CMS/excludes: technology not imported",
		"MySQL/: no importable detection pattern",
		"acme cms/dom: dom properties need a browser and are not supported",
	} {
		if !slices.Contains(reasons, r) {
			t.Errorf("quarantine lacks %q in %v", r, reasons)
		}
	}
	if res.Stats.Fallback != 1 || res.Stats.Ternaries != 1 || len(res.Stats.Merged) != 1 {
		t.Errorf("stats %+v", res.Stats)
	}
}

func TestConvertIsDeterministic(t *testing.T) {
	_, a := convertFixture(t)
	_, b := convertFixture(t)
	for _, f := range []string{"categories.yaml", "imported/acme-cms.yaml", "imported/php.yaml", "imported/_quarantine.json"} {
		x, _ := os.ReadFile(filepath.Join(a, f))
		y, _ := os.ReadFile(filepath.Join(b, f))
		if len(x) == 0 || string(x) != string(y) {
			t.Errorf("%s differs between runs", f)
		}
	}
}

// TestConvertUpstream converts a webappanalyzer checkout named by
// BUHIN_WAPPALYZER_DIR and loads every rule.
func TestConvertUpstream(t *testing.T) {
	src := os.Getenv("BUHIN_WAPPALYZER_DIR")
	if src == "" {
		t.Skip("BUHIN_WAPPALYZER_DIR not set")
	}
	res, err := Convert(src, "test")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := Write(res, filepath.Join(dir, "imported"), filepath.Join(dir, "categories.yaml")); err != nil {
		t.Fatal(err)
	}
	cats, err := rules.LoadCategories(filepath.Join(dir, "categories.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := rules.LoadDir(filepath.Join(dir, "imported"), cats)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != res.Stats.Rules {
		t.Fatalf("loaded %d of %d rules", len(loaded), res.Stats.Rules)
	}
}

func ids(list []*rules.Rule) []string {
	var out []string
	for _, r := range list {
		out = append(out, r.ID)
	}
	return out
}

func describe(s rules.Signal) string {
	parts := []string{s.In}
	add := func(k, v string) {
		if v != "" {
			parts = append(parts, k+"="+v)
		}
	}
	add("name", s.Name)
	add("path", s.Path)
	add("select", s.Select)
	add("attr", s.Attr)
	if s.Exists {
		parts = append(parts, "exists")
	}
	if s.Equals != nil {
		add("equals", *s.Equals)
	}
	add("contains", s.Contains)
	add("regex", s.Regex)
	add("version", s.Version)
	if s.Weight != nil {
		parts = append(parts, "weight="+strings.TrimRight(strings.TrimRight(strconvF(*s.Weight), "0"), "."))
	}
	return strings.Join(parts, " ")
}

func strconvF(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

func TestExpandTernaryRenumbersGroups(t *testing.T) {
	got, ok, err := expandTernary(`v(\d+)|(\d+\.\d+)`, `\1?\1:\2`)
	if !ok || err != nil || len(got) != 2 {
		t.Fatalf("%v %v %v", got, ok, err)
	}
	for _, c := range []struct {
		b        branch
		in, want string
	}{
		{got[0], "v14", "14"},
		{got[1], "2.5", "2.5"},
	} {
		re := regexp.MustCompile(c.b.expr)
		m := re.FindStringSubmatchIndex(c.in)
		if v := string(re.ExpandString(nil, c.b.version, c.in, m)); v != c.want {
			t.Errorf("%s %q version %q on %q = %q, want %q", c.b.suffix, c.b.expr, c.b.version, c.in, v, c.want)
		}
	}
}

// Upstream definitions are untrusted input: whatever technologies file
// converts, every rule it produces must load as buhin writes it.
func FuzzConvert(f *testing.F) {
	for _, name := range []string{"a.json", "m.json"} {
		data, err := os.ReadFile(filepath.Join("testdata", "src", "technologies", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte(`{"X":{"cats":[12],"js":{"x.y":"(a)?b\\;version:\\1?c:d"},"url":"^https?://x\\.example/(\\d)\\;version:\\1\\;confidence:20","requires":["Acme CMS"]}}`))
	cats, err := os.ReadFile(filepath.Join("testdata", "src", "categories.json"))
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		src := filepath.Join(dir, "src")
		os.MkdirAll(filepath.Join(src, "technologies"), 0o755)
		os.WriteFile(filepath.Join(src, "categories.json"), cats, 0o644)
		os.WriteFile(filepath.Join(src, "technologies", "f.json"), data, 0o644)
		res, err := Convert(dir, "0123abc")
		if err != nil {
			return
		}
		out := filepath.Join(dir, "imported")
		if err := Write(res, out, filepath.Join(dir, "categories.yaml")); err != nil {
			t.Fatalf("write: %v", err)
		}
		loaded, err := rules.LoadDir(out, res.Categories)
		if err != nil {
			t.Fatalf("converted rules do not load: %v", err)
		}
		if len(loaded) != len(res.Rules) {
			t.Fatalf("%d rules written, %d loaded", len(res.Rules), len(loaded))
		}
	})
}

// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func cats(t *testing.T) Categories {
	t.Helper()
	c, err := LoadCategories("testdata/categories.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSpecExampleLoads(t *testing.T) {
	r, err := LoadFile("testdata/next-js.yaml", cats(t))
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "next-js" || len(r.Detect.Any) != 5 || len(r.Detect.None) != 1 {
		t.Fatalf("unexpected rule: %+v", r)
	}
	g := r.Detect.Any[4]
	if !g.IsGroup() || len(g.All) != 2 || *g.Weight != 0.6 {
		t.Fatalf("all group: %+v", g)
	}
	if r.Detect.Any[2].Operator() != "regex" || r.Detect.Any[2].Version != "$1" {
		t.Fatalf("powered-by: %+v", r.Detect.Any[2])
	}
	if r.Relations.Implies[1].ID != "node-js" || *r.Relations.Implies[1].Weight != 0.6 {
		t.Fatalf("implies: %+v", r.Relations.Implies)
	}
	if !*r.Meta.OSS || r.Tests[0].Expect.Version != "14.2.5" || r.Provenance.Origin != OriginOwn {
		t.Fatalf("meta/tests/provenance: %+v %+v %+v", r.Meta, r.Tests, r.Provenance)
	}
}

func TestPatchExampleLoads(t *testing.T) {
	r, err := LoadFile("testdata/wordpress.yaml", cats(t))
	if err != nil {
		t.Fatal(err)
	}
	if r.Patch == nil || r.Patch.Disable[0] != "html-3" || r.Patch.Add[0].ID != "rest-api-link" || r.Patch.Set.Meta.Website != "https://wordpress.org" {
		t.Fatalf("patch: %+v", r.Patch)
	}
}

const minimal = `schema: buhin.rule/v1
id: demo
name: Demo
categories: [cms]
detect:
  any:
    - id: gen
      in: html.meta
      name: generator
      prefix: 'Demo'
provenance: {origin: own, license: GPL-3.0}
`

var position = regexp.MustCompile(`^demo\.yaml:\d+:\d+: `)

func TestLoadErrors(t *testing.T) {
	cases := []struct {
		name, from, to, want string
	}{
		{"unknown key", "      prefix: 'Demo'\n", "      prefix: 'Demo'\n      colour: red\n", "colour"},
		{"two operators", "      prefix: 'Demo'\n", "      prefix: 'Demo'\n      regex: 'Demo'\n", "2 operators (prefix, regex)"},
		{"no operator", "      prefix: 'Demo'\n", "", "no operator"},
		{"unknown category", "[cms]", "[nope]", `unknown category "nope"`},
		{"id mismatch", "id: demo", "id: other", `does not match the file name "demo"`},
		{"anchor", "categories: [cms]", "categories: &c [cms]", "anchors"},
		{"duplicate key", "name: Demo\n", "name: Demo\nname: Again\n", `duplicate key "name"`},
		{"tag", "name: Demo", "name: !!str Demo", "tags"},
		{"missing signal id", "    - id: gen\n      in", "    - in", "signal needs an id"},
		{"bad selector", "in: html.meta", "in: html.nope", "/detect/any/0/in"},
		{"probe path off the origin", "in: html.meta\n      name: generator", "in: probe.body\n      path: '@other.example/x'", "/detect/any/0/path"},
		{"probe without path", "in: html.meta\n      name: generator", "in: probe.body", "/detect/any/0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(minimal, c.from) {
				t.Fatalf("fixture lacks %q", c.from)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "demo.yaml")
			if err := os.WriteFile(path, []byte(strings.Replace(minimal, c.from, c.to, 1)), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadFile(path, cats(t))
			if err == nil {
				t.Fatal("no error")
			}
			msg := strings.TrimPrefix(err.Error(), dir+string(filepath.Separator))
			if !strings.Contains(msg, c.want) {
				t.Errorf("error %q lacks %q", msg, c.want)
			}
			if !position.MatchString(msg) {
				t.Errorf("error %q lacks file and position", msg)
			}
		})
	}
}

func TestMinimalLoadsAndMultipleDocumentsFail(t *testing.T) {
	if _, err := ParseYAML("demo.yaml", []byte(minimal)); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseYAML("demo.yaml", []byte(minimal+"---\n"+minimal)); err == nil || !strings.Contains(err.Error(), "multiple documents") {
		t.Fatalf("multiple documents: %v", err)
	}
}

func TestParseJSON(t *testing.T) {
	r, err := ParseJSON("p.json", []byte(`{"schema":"buhin.rule/v1","id":"x","name":"X","categories":["cms"],
		"detect":{"any":[{"id":"a","in":"page.url","contains":"/x/"}]},"provenance":{"origin":"ai-proposed","license":"GPL-3.0"}}`))
	if err != nil || r.Detect.Any[0].Contains != "/x/" {
		t.Fatalf("%v %+v", err, r)
	}
}

// A rule that loads must format to canonical YAML that loads again and
// formats to the same bytes: `rules check` rewrites files in place, and
// rule files and AI proposals are untrusted input.
func FuzzParseRule(f *testing.F) {
	for _, name := range []string{"testdata/next-js.yaml", "testdata/wordpress.yaml"} {
		data, err := os.ReadFile(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data, false)
	}
	f.Add([]byte("schema: buhin.rule/v1\nid: x\npatch:\n  disable: [a]\n  add:\n    - {id: b, in: html.raw, matches: '(?i)x(\\d+)', version: $1}\n"), false)
	f.Add([]byte(`{"schema":"buhin.rule/v1","id":"x","name":"X","categories":["cms"],"detect":{"any":[{"id":"a","in":"page.url","contains":"/x/"}]},"provenance":{"origin":"ai-proposed","license":"GPL-3.0"}}`), true)
	f.Add([]byte(`{"schema":"buhin.rule/v1","id":"x","name":"X\u0085\u007f","categories":["cms"],"detect":{"any":[{"id":"a","in":"page.url","contains":"/x/"}]},"provenance":{"origin":"ai-proposed","license":"GPL-3.0"}}`), true)
	f.Fuzz(func(t *testing.T, data []byte, asJSON bool) {
		parse := ParseYAML
		if asJSON {
			parse = ParseJSON
		}
		r, err := parse("f", data)
		if err != nil {
			return
		}
		canon, err := Format(r)
		if err != nil {
			t.Fatalf("format: %v", err)
		}
		again, err := ParseYAML("f", canon)
		if err != nil {
			t.Fatalf("canonical form does not load: %v\n%s", err, canon)
		}
		twice, err := Format(again)
		if err != nil || string(twice) != string(canon) {
			t.Fatalf("formatting is not stable: %v\n%s\n---\n%s", err, canon, twice)
		}
	})
}

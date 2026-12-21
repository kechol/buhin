// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"os"
	"strings"
	"testing"
)

func TestFormatRoundTrip(t *testing.T) {
	for _, f := range []string{"testdata/next-js.yaml", "testdata/wordpress.yaml"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		r, err := ParseYAML(f, data)
		if err != nil {
			t.Fatal(err)
		}
		out, err := Format(r)
		if err != nil {
			t.Fatal(err)
		}
		again, err := ParseYAML(f, out)
		if err != nil {
			t.Fatalf("%s: formatted rule does not load: %v\n%s", f, err, out)
		}
		out2, _ := Format(again)
		if string(out) != string(out2) {
			t.Fatalf("%s: formatting is not stable:\n%s\n---\n%s", f, out, out2)
		}
		if f == "testdata/next-js.yaml" {
			for _, want := range []string{"categories: [javascript-framework]", "regex: '^Next\\.js(?: (\\d[\\d.]*))?'", "version: '$1'", "- {id: react, weight: 1}", "select: 'script#__NEXT_DATA__'"} {
				if !strings.Contains(string(out), want) {
					t.Errorf("missing %q in\n%s", want, out)
				}
			}
		}
	}
}

func TestFormatFileKeepsComments(t *testing.T) {
	data, err := os.ReadFile("testdata/next-js.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out, err := FormatFile("next-js.yaml", data)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"# all group: matches when both match", "# a match cancels the detection", "# own / imported / user / ai-proposed"} {
		if !strings.Contains(string(out), c) {
			t.Errorf("comment %q lost:\n%s", c, out)
		}
	}
	again, err := FormatFile("next-js.yaml", out)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(out) {
		t.Fatalf("not idempotent:\n%s\n---\n%s", out, again)
	}
}

func TestFormatKeepsUnprintableCharacters(t *testing.T) {
	for _, s := range []string{"a\x01b", "a\x7fb", "a\u0085b", "a\u0090b", "a\u00a0b", "a\u2028b", "a\u2029b", "a\ufeffb", "a\ufffeb", "a\uffffb"} {
		r := &Rule{Schema: SchemaID, ID: "x", Name: s, Categories: []string{"cms"},
			Detect:     &Detect{Any: []Signal{{ID: "a", In: "html.raw", Contains: s}}},
			Provenance: &Provenance{Origin: "own", License: "GPL-3.0-only"}}
		out, err := Format(r)
		if err != nil {
			t.Errorf("%q: %v", s, err)
			continue
		}
		back, err := ParseYAML("x.yaml", out)
		if err != nil {
			t.Errorf("%q: canonical form does not load: %v\n%s", s, err, out)
			continue
		}
		if back.Name != s || back.Detect.Any[0].Contains != s {
			t.Errorf("%q came back as %q / %q:\n%s", s, back.Name, back.Detect.Any[0].Contains, out)
		}
	}
}

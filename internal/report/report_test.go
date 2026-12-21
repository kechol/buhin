// SPDX-License-Identifier: GPL-3.0-only

package report

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/rules"
	"github.com/kechol/buhin/schema"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const nextRule = `schema: buhin.rule/v1
id: next-js
name: Next.js
categories: [javascript-framework]
detect:
  any:
    - {id: static-path, in: html.script.src, contains: '/_next/static/', weight: 0.7}
    - {id: powered-by, in: http.header, name: x-powered-by, regex: '^Next\.js(?: (\d[\d.]*))?', version: '$1', weight: 0.9}
relations: {implies: [{id: react}]}
meta: {cpe: 'cpe:2.3:a:vercel:next.js'}
provenance: {origin: own, license: GPL-3.0}
`

const reactRule = `schema: buhin.rule/v1
id: react
name: React
categories: [javascript-framework]
detect:
  any:
    - {id: devtools, in: html.script.inline, contains: '__REACT_DEVTOOLS', weight: 0.4}
provenance: {origin: own, license: GPL-3.0}
`

func sample(t *testing.T, at time.Time) *Result {
	t.Helper()
	var list []*rules.Rule
	for _, y := range []string{nextRule, reactRule} {
		r, err := rules.ParseYAML("t.yaml", []byte(y))
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, r)
	}
	ev := evidence.Finalize([]evidence.Evidence{
		{In: "html.script.src", Value: "/_next/static/chunks/main-4f2a.js", URL: "https://www.example.com/", Scope: evidence.FirstParty, Mode: evidence.Passive},
		{In: "http.header", Name: "x-powered-by", Value: "Next.js 14.2.5", URL: "https://www.example.com/", Scope: evidence.FirstParty, Mode: evidence.Passive},
		{In: "http.header", Name: "x-edge-region", Value: "nrt", URL: "https://www.example.com/", Scope: evidence.FirstParty, Mode: evidence.Passive},
	}, evidence.NewRedactor(nil))
	e := detect.NewEngine(list)
	j := e.Judge(ev, map[evidence.Mode]bool{evidence.Passive: true, evidence.Assets: true})
	j.Unexplain(ev)
	r := New(Meta{Input: "example.com", Target: "https://www.example.com/", Status: evidence.StatusOK, ScannedAt: at,
		Flags: []string{}, Rules: "2026.12.1", StatusCode: 200}, j, ev, nil)
	r.Elapsed = 4200 * time.Millisecond
	return r
}

func TestJSONConformsToSchema(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, sample(t, time.Now())); err != nil {
		t.Fatal(err)
	}
	if strings.Count(buf.String(), "\n") != 1 {
		t.Fatalf("not one line: %q", buf.String())
	}
	doc, _ := jsonschema.UnmarshalJSON(bytes.NewReader(schema.ResultV1))
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("urn:buhin:schema:result.v1", doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile("urn:buhin:schema:result.v1")
	if err != nil {
		t.Fatal(err)
	}
	inst, err := jsonschema.UnmarshalJSON(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if err := sch.Validate(inst); err != nil {
		t.Fatalf("%#v", err)
	}
}

func TestJSONIsDeterministic(t *testing.T) {
	var a, b bytes.Buffer
	_ = WriteJSON(&a, sample(t, time.Date(2026, 12, 16, 0, 25, 0, 0, time.UTC)))
	_ = WriteJSON(&b, sample(t, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)))
	strip := regexp.MustCompile(`"scanned_at":"[^"]*"`)
	if strip.ReplaceAllString(a.String(), "") != strip.ReplaceAllString(b.String(), "") {
		t.Fatalf("outputs differ:\n%s\n%s", a.String(), b.String())
	}
	var r map[string]any
	_ = json.Unmarshal(a.Bytes(), &r)
	techs := r["technologies"].([]any)
	first := techs[0].(map[string]any)
	if first["id"] != "next-js" || first["version"] != "14.2.5" || first["cpe"] != "cpe:2.3:a:vercel:next.js:14.2.5" || first["confidence"] != 0.97 {
		t.Fatalf("first technology: %v", first)
	}
	implied := techs[1].(map[string]any)
	if implied["source"] != "implied" || implied["evidence"].([]any)[0].(map[string]any)["rule"] != "implied-by:next-js" {
		t.Fatalf("implied: %v", implied)
	}
}

func TestText(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteText(&buf, sample(t, time.Now()), TextOptions{}); err != nil {
		t.Fatal(err)
	}
	want := "https://www.example.com/  (200, 4.2s)\n" +
		"\n" +
		"javascript-framework\n" +
		"  ● Next.js 14.2.5  0.97  header: x-powered-by / script: /_next/static/chunks/ma…\n" +
		"  ● React           0.97  implied by next-js\n" +
		"\n" +
		"● confirmed  ◐ likely  ○ possible    unexplained evidence: 1 (show with -v)\n"
	if buf.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", buf.String(), want)
	}
	buf.Reset()
	_ = WriteText(&buf, sample(t, time.Now()), TextOptions{Verbose: true, Color: true})
	for _, s := range []string{"\x1b[32m●\x1b[0m", "\nunexplained evidence\n  e2 http.header x-edge-region = nrt\n", "e3 http.header x-powered-by = Next.js 14.2.5  [next-js#powered-by]"} {
		if !strings.Contains(buf.String(), s) {
			t.Errorf("verbose output lacks %q:\n%s", s, buf.String())
		}
	}
}

func TestTextEscapesControlCharacters(t *testing.T) {
	r := sample(t, time.Now())
	r.Technologies[0].Name = "Evil\x1b]0;pwned\x07\u202eName"
	r.Warnings = []string{"bad\x1b[2Jwarning"}
	var buf bytes.Buffer
	_ = WriteText(&buf, r, TextOptions{Verbose: true})
	out := buf.String()
	if strings.ContainsAny(out, "\x1b\x07\u202e") {
		t.Fatalf("control characters reached the output: %q", out)
	}
	if !strings.Contains(out, `Evil\x1b]0;pwned\x07\u202eName`) || !strings.Contains(out, `bad\x1b[2Jwarning`) {
		t.Fatalf("escaped forms missing: %q", out)
	}
}

func TestSafeInvalidUTF8(t *testing.T) {
	cases := map[string]string{
		"a\x9b2Jb":      `a\x9b2Jb`,
		"a\u200bb":      `a\u200bb`,
		"a\u061cb":      `a\u061cb`,
		"plain café 日本": "plain café 日本",
	}
	for in, want := range cases {
		if got := Safe(in); got != want {
			t.Errorf("Safe(%q) = %q, want %q", in, got, want)
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/rules"
	"github.com/kechol/buhin/schema"
)

const (
	ruleReferencePath = "../../docs/rule-reference.md"
	categoriesPath    = "../../rules/categories.yaml"
	specPath          = "../../docs/spec.md"
)

// node is the part of JSON Schema that rule.v1.schema.json uses.
type node struct {
	Ref              string           `json:"$ref"`
	Type             string           `json:"type"`
	Const            any              `json:"const"`
	Enum             []string         `json:"enum"`
	EnumDescriptions []string         `json:"enumDescriptions"`
	Description      string           `json:"description"`
	Required         []string         `json:"required"`
	Properties       properties       `json:"properties"`
	Items            *node            `json:"items"`
	AdditionalProps  json.RawMessage  `json:"additionalProperties"`
	OneOf            []*node          `json:"oneOf"`
	Else             *node            `json:"else"`
	Defs             map[string]*node `json:"$defs"`
}

// properties keeps the order of the schema file, which puts the fields a
// reader needs first.
type properties struct {
	names []string
	nodes map[string]*node
}

func (p *properties) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, &p.nodes); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err := dec.Token(); err != nil {
		return err
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		p.names = append(p.names, key.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return err
		}
	}
	return nil
}

func loadRuleSchema(t *testing.T) *node {
	t.Helper()
	var n node
	if err := json.Unmarshal(schema.RuleV1, &n); err != nil {
		t.Fatal(err)
	}
	return &n
}

// TestRuleReference keeps docs/rule-reference.md equal to the rule schema,
// the selector modes and the categories (D-024);
// `go test ./cmd/buhin -run TestRuleReference -update` rewrites it.
func TestRuleReference(t *testing.T) {
	cats, err := rules.LoadCategories(categoriesPath)
	if err != nil {
		t.Fatal(err)
	}
	got := ruleReference(t, loadRuleSchema(t), cats)
	if *update {
		if err := os.WriteFile(ruleReferencePath, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(ruleReferencePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Fatal("docs/rule-reference.md is out of date; run go test ./cmd/buhin -run TestRuleReference -update")
	}
}

// TestSpecSelectors keeps the selector table of spec §5.2 naming the
// selectors of the rule schema.
func TestSpecSelectors(t *testing.T) {
	spec, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	section := regexp.MustCompile(`(?s)\n### 5\.2 Selectors\n(.*?)\n### `).FindSubmatch(spec)
	if section == nil {
		t.Fatal("spec §5.2 not found")
	}
	var inSpec []string
	for _, line := range strings.Split(string(section[1]), "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 3 || !strings.Contains(cells[1], "`") {
			continue
		}
		for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(cells[1], -1) {
			inSpec = append(inSpec, m[1])
		}
	}
	slices.Sort(inSpec)
	inSchema := slices.Sorted(slices.Values(loadRuleSchema(t).Defs["selector"].Enum))
	if !slices.Equal(inSpec, inSchema) {
		t.Fatalf("spec §5.2 lists %v, the rule schema %v", inSpec, inSchema)
	}
}

// collectedWhen says which scans produce a selector's evidence (spec §4.1).
var collectedWhen = map[evidence.Mode]string{
	evidence.Passive: "always",
	evidence.Assets:  "always",
	evidence.Render:  "with `--render`",
	evidence.Active:  "with `--active`",
}

// sections are the objects of the rule format, in the order the reference
// lists them; the first is the rule file itself.
var sections = []struct{ title, def, intro string }{
	{"Rule file", "", "A rule file is one YAML file per technology. A patch file has only `schema`, `id` and `patch`; the fields marked required are required in every other file. A slug is lowercase letters, digits and `-`."},
	{"detect", "detect", ""},
	{"Signal", "signal", ""},
	{"`all` group", "group", "An item of `detect.any` or `patch.add` that has `all` is a group; any other item is a signal."},
	{"relations", "relations", ""},
	{"meta", "meta", ""},
	{"Test", "test", "An item of `tests`."},
	{"provenance", "provenance", ""},
	{"patch", "patch", "See [spec §6.5](spec.md#65-patches) for the order in which patches apply."},
}

// refNames name the referenced definitions in the Type column.
var refNames = map[string]string{
	"slug":       "slug",
	"signalId":   "signal ID",
	"weight":     "number from 0 to 1",
	"selector":   "[selector](#selectors)",
	"signal":     "[signal](#signal)",
	"anyItem":    "[signal](#signal) or [`all` group](#all-group)",
	"detect":     "[detect](#detect)",
	"relations":  "[relations](#relations)",
	"meta":       "[meta](#meta)",
	"test":       "[test](#test)",
	"provenance": "[provenance](#provenance)",
	"patch":      "[patch](#patch)",
}

func ruleReference(t *testing.T, s *node, cats rules.Categories) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("# Rule format reference\n\n")
	b.WriteString("<!-- Generated from schema/rule.v1.schema.json, the selector modes and rules/categories.yaml by `go test ./cmd/buhin -run TestRuleReference -update`. Do not edit. -->\n\n")
	b.WriteString("Every field of a rule file (`buhin.rule/v1`). How to write and test rules is in [the guide](rules.md); how buhin judges them is in [the specification](spec.md#6-rule-format-buhinrulev1).\n\n")
	for _, sec := range sections {
		obj := s
		if sec.def != "" {
			obj = s.Defs[sec.def]
			if obj == nil {
				t.Fatalf("schema has no $defs/%s", sec.def)
			}
		}
		fmt.Fprintf(&b, "## %s\n\n", sec.title)
		if sec.intro != "" {
			fmt.Fprintf(&b, "%s\n\n", sec.intro)
		}
		required := obj.Required
		if obj.Else != nil {
			required = append(slices.Clone(required), obj.Else.Required...)
		}
		b.WriteString("| Field | Required | Type | Meaning |\n| --- | --- | --- | --- |\n")
		writeFields(t, &b, "", obj, required)
		b.WriteString("\n")
		if len(obj.OneOf) > 0 {
			var ops []string
			for _, o := range obj.OneOf {
				ops = append(ops, "`"+strings.Join(o.Required, "`, `")+"`")
			}
			fmt.Fprintf(&b, "A signal has exactly one operator: %s. Matching ignores case unless `case` is `true`.\n\n", strings.Join(ops, ", "))
		}
	}
	writeSelectors(t, &b, s.Defs["selector"])
	b.WriteString("## Categories\n\n")
	b.WriteString("The slugs `categories` and `requires_category` accept, from `rules/categories.yaml`.\n\n")
	b.WriteString("| Slug | Name |\n| --- | --- |\n")
	for _, slug := range slices.Sorted(maps.Keys(cats)) {
		fmt.Fprintf(&b, "| `%s` | %s |\n", slug, cellEscaper.Replace(cats[slug].Name))
	}
	return b.String()
}

// writeFields writes one row per property, and rows for the properties of an
// object written inline (`expect.detected`) or of an array of such objects
// (`implies[].id`).
func writeFields(t *testing.T, b *strings.Builder, prefix string, obj *node, required []string) {
	t.Helper()
	for _, name := range obj.Properties.names {
		p := obj.Properties.nodes[name]
		if p.Description == "" {
			t.Errorf("schema property %s%s has no description", prefix, name)
		}
		req := ""
		if slices.Contains(required, name) {
			req = "yes"
		}
		fmt.Fprintf(b, "| `%s%s` | %s | %s | %s |\n", prefix, name, req, typeOf(t, p), strings.ReplaceAll(p.Description, "|", `\|`))
		switch {
		case p.Properties.names != nil:
			writeFields(t, b, prefix+name+".", p, p.Required)
		case p.Items != nil && p.Items.Properties.names != nil:
			writeFields(t, b, prefix+name+"[].", p.Items, p.Items.Required)
		}
	}
}

func typeOf(t *testing.T, p *node) string {
	t.Helper()
	switch {
	case p.Ref != "":
		name := strings.TrimPrefix(p.Ref, "#/$defs/")
		if refNames[name] == "" {
			t.Fatalf("no name for %s", p.Ref)
		}
		return refNames[name]
	case p.Const != nil:
		return fmt.Sprintf("`%v`", p.Const)
	case p.Enum != nil:
		return "`" + strings.Join(p.Enum, "`, `") + "`"
	case p.Type == "array":
		return "list of " + typeOf(t, p.Items)
	case p.Type == "object" && len(p.AdditionalProps) > 0 && string(p.AdditionalProps) != "false":
		return "map of text to text"
	case p.Type == "string":
		return "text"
	case p.Type == "boolean":
		return "`true` or `false`"
	case p.Type == "object":
		return "object"
	}
	t.Fatalf("no type name for %+v", p)
	return ""
}

func writeSelectors(t *testing.T, b *strings.Builder, sel *node) {
	t.Helper()
	if len(sel.EnumDescriptions) != len(sel.Enum) {
		t.Fatalf("the selector enum has %d values and %d enumDescriptions", len(sel.Enum), len(sel.EnumDescriptions))
	}
	b.WriteString("## Selectors\n\n")
	b.WriteString("The values of a signal's `in`. A signal whose evidence was not collected counts as not evaluated, not as a mismatch. Default weights are in [spec §7.2](spec.md#72-confidence).\n\n")
	b.WriteString("| Selector | Matched against | Collected |\n| --- | --- | --- |\n")
	for i, name := range sel.Enum {
		mode, ok := detect.SelectorMode[name]
		if !ok {
			t.Fatalf("selector %s has no mode in detect.SelectorMode", name)
		}
		fmt.Fprintf(b, "| `%s` | %s | %s |\n", name, strings.ReplaceAll(sel.EnumDescriptions[i], "|", `\|`), collectedWhen[mode])
	}
	if len(detect.SelectorMode) != len(sel.Enum) {
		t.Fatalf("detect.SelectorMode has %d selectors, the rule schema %d", len(detect.SelectorMode), len(sel.Enum))
	}
	b.WriteString("\n")
}

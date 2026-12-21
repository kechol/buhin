// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"regexp"
	"strings"
)

// SchemaID is the value of the schema key of every rule (spec §6.2).
const SchemaID = "buhin.rule/v1"

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// Slug is the ID form of a name (spec §6.7): lower-cased, each run of
// other characters replaced by one '-', with no '-' at either end. It
// gives technology IDs and category slugs.
func Slug(name string) string {
	return strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(name), "-"), "-")
}

// Rule is one technology's detection definition, or a patch when Patch is
// set (spec §6.2, §6.5).
type Rule struct {
	Schema     string      `json:"schema"`
	ID         string      `json:"id"`
	Name       string      `json:"name,omitempty"`
	Categories []string    `json:"categories,omitempty"`
	Detect     *Detect     `json:"detect,omitempty"`
	Relations  *Relations  `json:"relations,omitempty"`
	Meta       *Meta       `json:"meta,omitempty"`
	Tests      []Test      `json:"tests,omitempty"`
	Provenance *Provenance `json:"provenance,omitempty"`
	Patch      *Patch      `json:"patch,omitempty"`
}

// Detect holds the conditions of a rule (spec §6.4).
type Detect struct {
	Any  []Signal `json:"any"`
	None []Signal `json:"none,omitempty"`
}

// Signal is one matching condition, or an all group when All is set.
type Signal struct {
	ID         string            `json:"id,omitempty"`
	In         string            `json:"in,omitempty"`
	Name       string            `json:"name,omitempty"`
	Path       string            `json:"path,omitempty"`
	Select     string            `json:"select,omitempty"`
	Attr       string            `json:"attr,omitempty"`
	Exists     bool              `json:"exists,omitempty"`
	Equals     *string           `json:"equals,omitempty"`
	OneOf      []string          `json:"one_of,omitempty"`
	Prefix     string            `json:"prefix,omitempty"`
	Suffix     string            `json:"suffix,omitempty"`
	Contains   string            `json:"contains,omitempty"`
	Regex      string            `json:"regex,omitempty"`
	Case       bool              `json:"case,omitempty"`
	Weight     *float64          `json:"weight,omitempty"`
	Version    string            `json:"version,omitempty"`
	VersionMap map[string]string `json:"version_map,omitempty"`
	Identifier *Identifier       `json:"identifier,omitempty"`
	All        []Signal          `json:"all,omitempty"`
}

// Identifier names the account ID a signal's match carries (spec §6.2).
type Identifier struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// IsGroup reports whether s is an all group.
func (s *Signal) IsGroup() bool { return len(s.All) > 0 }

// Signals returns every non-group signal of the rule: detect.any,
// detect.none and patch.add, with group members in place of their groups.
func (r *Rule) Signals() []Signal {
	var out []Signal
	var walk func([]Signal)
	walk = func(sigs []Signal) {
		for _, s := range sigs {
			if s.IsGroup() {
				walk(s.All)
			} else {
				out = append(out, s)
			}
		}
	}
	if r.Detect != nil {
		walk(r.Detect.Any)
		walk(r.Detect.None)
	}
	if r.Patch != nil {
		walk(r.Patch.Add)
	}
	return out
}

// Operator returns the name of the signal's operator (spec §6.3).
func (s *Signal) Operator() string {
	switch {
	case s.Exists:
		return "exists"
	case s.Equals != nil:
		return "equals"
	case s.OneOf != nil:
		return "one_of"
	case s.Prefix != "":
		return "prefix"
	case s.Suffix != "":
		return "suffix"
	case s.Contains != "":
		return "contains"
	case s.Regex != "":
		return "regex"
	}
	return ""
}

// Relations links technologies to each other (spec §7.3).
type Relations struct {
	Implies          []Implied `json:"implies,omitempty"`
	Requires         []string  `json:"requires,omitempty"`
	RequiresCategory []string  `json:"requires_category,omitempty"`
	Excludes         []string  `json:"excludes,omitempty"`
}

// Implied is one implied technology with the weight of the implication.
type Implied struct {
	ID     string   `json:"id"`
	Weight *float64 `json:"weight,omitempty"`
}

// Meta is information about a technology that is not used for detection.
type Meta struct {
	Website     string   `json:"website,omitempty"`
	CPE         string   `json:"cpe,omitempty"`
	OSS         *bool    `json:"oss,omitempty"`
	SaaS        *bool    `json:"saas,omitempty"`
	Pricing     []string `json:"pricing,omitempty"`
	Description string   `json:"description,omitempty"`
}

// Test is a bundle with the expected result for the rule.
type Test struct {
	Bundle string `json:"bundle"`
	Expect Expect `json:"expect"`
}

// Expect is the expected result of a test.
type Expect struct {
	Detected bool   `json:"detected"`
	Version  string `json:"version,omitempty"`
}

// Provenance records where a rule came from.
type Provenance struct {
	Origin   string  `json:"origin"`
	License  string  `json:"license"`
	Verified string  `json:"verified,omitempty"`
	Source   *Source `json:"source,omitempty"`
}

// Source is the imported repository and commit.
type Source struct {
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
}

// Origins of provenance.origin.
const (
	OriginOwn        = "own"
	OriginImported   = "imported"
	OriginUser       = "user"
	OriginAIProposed = "ai-proposed"
)

// Patch changes part of a distributed rule (spec §6.5).
type Patch struct {
	Disable []string  `json:"disable,omitempty"`
	Add     []Signal  `json:"add,omitempty"`
	Set     *PatchSet `json:"set,omitempty"`
}

// PatchSet overrides top-level fields.
type PatchSet struct {
	Name       string     `json:"name,omitempty"`
	Categories []string   `json:"categories,omitempty"`
	Relations  *Relations `json:"relations,omitempty"`
	Meta       *Meta      `json:"meta,omitempty"`
}

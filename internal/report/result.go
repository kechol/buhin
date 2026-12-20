// SPDX-License-Identifier: GPL-3.0-only

package report

import (
	"slices"
	"time"
	"unicode/utf8"

	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/evidence"
)

// Schema is the value of the schema key of every result.
const Schema = "buhin/v1"

// Statuses of a scan (spec §9.1).
const (
	StatusOK      = "ok"
	StatusBlocked = "blocked"
	StatusError   = "error"
)

// Result is the JSON output of one target (spec §9.1).
type Result struct {
	Schema       string       `json:"schema"`
	Input        string       `json:"input"`
	Target       string       `json:"target"`
	Status       string       `json:"status"`
	Error        string       `json:"error,omitempty"`
	ScannedAt    string       `json:"scanned_at"`
	Flags        []string     `json:"flags"`
	Rules        string       `json:"rules"`
	Technologies []Technology `json:"technologies"`
	Identifiers  []Identifier `json:"identifiers"`
	Suppressed   []Technology `json:"suppressed"`
	Unexplained  []Evidence   `json:"unexplained"`
	Warnings     []string     `json:"warnings"`
	AI           *AI          `json:"ai,omitempty"`

	// StatusCode and Elapsed appear in the text header only.
	StatusCode int           `json:"-"`
	Elapsed    time.Duration `json:"-"`
}

// Technology is one detection, or a suppressed one when Reason is set.
type Technology struct {
	ID         *string    `json:"id"`
	Name       string     `json:"name"`
	Categories []string   `json:"categories"`
	Version    *string    `json:"version"`
	CPE        string     `json:"cpe,omitempty"`
	Confidence float64    `json:"confidence"`
	Source     string     `json:"source"`
	Scope      string     `json:"scope"`
	Reason     string     `json:"reason,omitempty"`
	Evidence   []Evidence `json:"evidence"`

	weights []float64
}

// Evidence is evidence cited in a result, or unexplained evidence.
type Evidence struct {
	ID     string `json:"id,omitempty"`
	Rule   string `json:"rule,omitempty"`
	In     string `json:"in,omitempty"`
	Name   string `json:"name,omitempty"`
	Path   string `json:"path,omitempty"`
	Select string `json:"select,omitempty"`
	Attr   string `json:"attr,omitempty"`
	Value  string `json:"value,omitempty"`
	URL    string `json:"url,omitempty"`
}

// Identifier is an account ID found on the page (spec §9.1).
type Identifier struct {
	Type     string   `json:"type"`
	Value    string   `json:"value"`
	Evidence []string `json:"evidence"`
}

// AI describes the LLM call of --ai.
type AI struct {
	Model         string `json:"model"`
	PromptVersion int    `json:"prompt_version"`
	InputTokens   int    `json:"input_tokens"`
	OutputTokens  int    `json:"output_tokens"`
	Cached        bool   `json:"cached,omitempty"`
}

// Meta is what a result needs besides the judgment.
type Meta struct {
	Input      string
	Target     string
	Status     string
	Error      string
	ScannedAt  time.Time
	Flags      []string
	Rules      string
	StatusCode int
	Elapsed    time.Duration
}

// New builds the result of one target from its judgment.
func New(m Meta, j *detect.Judgment, ev []evidence.Evidence, warnings []string) *Result {
	byID := make(map[string]*evidence.Evidence, len(ev))
	for i := range ev {
		byID[ev[i].ID] = &ev[i]
	}
	r := &Result{
		Schema: Schema, Input: m.Input, Target: m.Target, Status: m.Status, Error: m.Error,
		ScannedAt: m.ScannedAt.Format(time.RFC3339), Flags: nonNil(m.Flags), Rules: m.Rules,
		Technologies: []Technology{}, Identifiers: []Identifier{}, Suppressed: []Technology{}, Unexplained: []Evidence{},
		Warnings:   nonNil(slices.Concat(warnings, j.Warnings)),
		StatusCode: m.StatusCode, Elapsed: m.Elapsed,
	}
	slices.Sort(r.Warnings)
	r.Warnings = slices.Compact(r.Warnings)
	for _, d := range j.Technologies {
		r.Technologies = append(r.Technologies, technology(d, byID))
	}
	for _, s := range j.Suppressed {
		t := technology(s.Detection, byID)
		t.Reason = s.Reason
		r.Suppressed = append(r.Suppressed, t)
	}
	for _, x := range j.Unexplained {
		r.Unexplained = append(r.Unexplained, cite(&x, ""))
	}
	return r
}

func technology(d detect.Detection, byID map[string]*evidence.Evidence) Technology {
	t := Technology{
		Name: d.Name, Categories: nonNil(d.Categories), CPE: d.CPE,
		Confidence: d.Confidence, Source: d.Source, Scope: string(d.Scope), Evidence: []Evidence{},
	}
	if d.ID != "" {
		t.ID = &d.ID
	}
	if d.Version != "" {
		t.Version = &d.Version
	}
	if d.Source == detect.SourceAI {
		t.Reason = d.Reason
	}
	for _, ref := range d.Refs {
		x := byID[ref.ID]
		if x == nil {
			t.Evidence = append(t.Evidence, Evidence{Rule: ref.Rule})
			t.weights = append(t.weights, 0)
			continue
		}
		t.Evidence = append(t.Evidence, cite(x, ref.Rule))
		t.weights = append(t.weights, ref.Weight)
	}
	return t
}

func cite(x *evidence.Evidence, rule string) Evidence {
	return Evidence{ID: x.ID, Rule: rule, In: x.In, Name: x.Name, Path: x.Path, Select: x.Select, Attr: x.Attr, Value: Truncate(x.Value, config.OutputValueMaxChars)}
}

// Truncate cuts s to n characters, marking the cut with "…".
func Truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

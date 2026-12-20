// SPDX-License-Identifier: GPL-3.0-only

package report

import (
	"cmp"
	"fmt"
	"github.com/kechol/buhin/internal/evidence"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kechol/buhin/internal/detect"
)

// TextOptions control the text output (spec §9.2).
type TextOptions struct {
	Verbose bool
	Color   bool
}

var marks = map[string]string{"confirmed": "●", "likely": "◐", "possible": "○"}

var colors = map[string]string{"confirmed": "\x1b[32m", "likely": "\x1b[33m", "possible": "\x1b[2m"}

const reset = "\x1b[0m"

// WriteText writes the human-readable result of one target.
func WriteText(w io.Writer, r *Result, o TextOptions) error {
	var b strings.Builder
	b.WriteString(header(r))
	b.WriteString("\n")
	if r.Status == evidence.StatusError {
		fmt.Fprintf(&b, "\n  error: %s\n", safe(r.Error))
	}

	var shown []Technology
	for _, t := range r.Technologies {
		band := detect.Band(t.Confidence)
		if band == "confirmed" || band == "likely" || band == "possible" && o.Verbose {
			shown = append(shown, t)
		}
	}
	width := 0
	for _, t := range shown {
		width = max(width, utf8.RuneCountInString(label(t)))
	}
	for _, g := range groupByCategory(shown) {
		fmt.Fprintf(&b, "\n%s\n", safe(g.category))
		for _, t := range g.techs {
			band := detect.Band(t.Confidence)
			mark := marks[band]
			if o.Color {
				mark = colors[band] + mark + reset
			}
			name := label(t)
			pad := strings.Repeat(" ", width-utf8.RuneCountInString(name))
			fmt.Fprintf(&b, "  %s %s%s  %.2f  %s\n", mark, name, pad, t.Confidence, summary(t))
			if o.Verbose {
				for _, e := range t.Evidence {
					fmt.Fprintf(&b, "      %s\n", describe(e))
				}
			}
		}
	}
	if len(r.Identifiers) > 0 {
		b.WriteString("\nidentifiers\n")
		for _, x := range r.Identifiers {
			fmt.Fprintf(&b, "  %s %s\n", safe(x.Type), safe(x.Value))
		}
	}
	if o.Verbose && len(r.Unexplained) > 0 {
		b.WriteString("\nunexplained evidence\n")
		for _, e := range r.Unexplained {
			fmt.Fprintf(&b, "  %s %s\n", e.ID, describe(e))
		}
	}
	if o.Verbose {
		for _, warn := range r.Warnings {
			fmt.Fprintf(&b, "\nwarning: %s", safe(warn))
		}
		if len(r.Warnings) > 0 {
			b.WriteString("\n")
		}
	}
	b.WriteString("\n● confirmed  ◐ likely  ○ possible")
	if !o.Verbose && len(r.Unexplained) > 0 {
		fmt.Fprintf(&b, "    unexplained evidence: %d (show with -v)", len(r.Unexplained))
	}
	b.WriteString("\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func header(r *Result) string {
	target := r.Target
	var parts []string
	switch r.Status {
	case evidence.StatusOK:
		if r.StatusCode != 0 {
			parts = append(parts, fmt.Sprint(r.StatusCode))
		}
	default:
		parts = append(parts, r.Status)
	}
	parts = append(parts, r.Flags...)
	if r.Elapsed > 0 {
		parts = append(parts, fmt.Sprintf("%.1fs", r.Elapsed.Seconds()))
	}
	if len(parts) == 0 {
		return safe(target)
	}
	return safe(fmt.Sprintf("%s  (%s)", target, strings.Join(parts, ", ")))
}

func label(t Technology) string {
	if t.Version != nil {
		return safe(t.Name + " " + *t.Version)
	}
	return safe(t.Name)
}

type group struct {
	category string
	techs    []Technology
}

// groupByCategory groups by each technology's first category. Groups are
// ordered by their highest confidence, then by name.
func groupByCategory(techs []Technology) []group {
	idx := map[string]int{}
	var out []group
	for _, t := range techs {
		cat := "uncategorized"
		if len(t.Categories) > 0 {
			cat = t.Categories[0]
		}
		i, ok := idx[cat]
		if !ok {
			i = len(out)
			idx[cat] = i
			out = append(out, group{category: cat})
		}
		out[i].techs = append(out[i].techs, t)
	}
	slices.SortStableFunc(out, func(a, b group) int {
		return cmp.Or(cmp.Compare(b.techs[0].Confidence, a.techs[0].Confidence), cmp.Compare(a.category, b.category))
	})
	return out
}

// summary shows the one or two heaviest pieces of evidence with distinct
// selectors, and how many more there are.
func summary(t Technology) string {
	if t.Source == detect.SourceAI {
		ids := make([]string, 0, len(t.Evidence))
		for _, e := range t.Evidence {
			ids = append(ids, e.ID)
		}
		return "[AI] " + safe(strings.Join(ids, ", "))
	}
	order := make([]int, len(t.Evidence))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(t.weights[b], t.weights[a]) })
	var picked []string
	seen := map[string]bool{}
	for _, i := range order {
		e := t.Evidence[i]
		if seen[e.In] {
			continue
		}
		seen[e.In] = true
		picked = append(picked, short(e))
		if len(picked) == 2 {
			break
		}
	}
	s := safe(strings.Join(picked, " / "))
	if more := len(t.Evidence) - len(picked); more > 0 {
		s += fmt.Sprintf(" and %d more", more)
	}
	return s
}

// short is the compact form of evidence used in summaries.
func short(e Evidence) string {
	if strings.HasPrefix(e.Rule, "implied-by:") {
		return "implied by " + strings.TrimPrefix(e.Rule, "implied-by:")
	}
	kind, sub, _ := strings.Cut(e.In, ".")
	switch {
	case e.In == "http.header", e.In == "http.cookie", e.In == "html.meta":
		return map[string]string{"http.header": "header", "http.cookie": "cookie", "html.meta": "meta"}[e.In] + ": " + e.Name
	case kind == "dns":
		return "dns: " + strings.ToUpper(sub)
	case e.In == "js.global":
		return "js: " + e.Path
	case e.In == "html.script.src":
		return "script: " + Truncate(e.Value, 24)
	case e.In == "html.dom":
		return "dom: " + Truncate(e.Select, 24)
	}
	return e.In + ": " + Truncate(e.Value, 24)
}

// describe is the full form of evidence used with -v.
func describe(e Evidence) string {
	return safe(describeRaw(e))
}

func describeRaw(e Evidence) string {
	var b strings.Builder
	if e.ID != "" {
		b.WriteString(e.ID + " ")
	}
	if e.In == "" {
		return b.String() + e.Rule
	}
	b.WriteString(e.In)
	for _, k := range []string{e.Name, e.Path, e.Select, e.Attr} {
		if k != "" {
			b.WriteString(" " + k)
		}
	}
	if e.Value != "" {
		b.WriteString(" = " + Truncate(e.Value, 80))
	}
	if e.Rule != "" {
		b.WriteString("  [" + e.Rule + "]")
	}
	return b.String()
}

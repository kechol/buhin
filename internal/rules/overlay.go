// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Overlay layers rule sets in order (spec §6.5): imported or own rules,
// then distributed patches, then user rules. A complete rule replaces an
// earlier one with the same id; a patch changes it. A patch that cannot be
// applied is skipped and reported, leaving the rule as it was. Inputs are
// not modified. The result is sorted by id.
func Overlay(layers ...[]*Rule) ([]*Rule, error) {
	byID := map[string]*Rule{}
	var errs []error
	for _, layer := range layers {
		for _, r := range layer {
			if r.Patch == nil {
				byID[r.ID] = r
				continue
			}
			base := byID[r.ID]
			if base == nil {
				errs = append(errs, fmt.Errorf("patch %s: no rule with that id", r.ID))
				continue
			}
			patched, err := applyPatch(base, r.Patch)
			if err != nil {
				errs = append(errs, fmt.Errorf("patch %s: %w", r.ID, err))
				continue
			}
			byID[r.ID] = patched
		}
	}
	out := make([]*Rule, 0, len(byID))
	for _, r := range byID {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b *Rule) int { return strings.Compare(a.ID, b.ID) })
	return out, errors.Join(errs...)
}

// applyPatch returns a copy of base with the patch applied.
func applyPatch(base *Rule, p *Patch) (*Rule, error) {
	r := *base
	d := Detect{Any: slices.Clone(base.Detect.Any), None: slices.Clone(base.Detect.None)}
	r.Detect = &d
	for _, id := range p.Disable {
		before := len(d.Any) + len(d.None)
		match := func(s Signal) bool { return s.ID == id }
		d.Any = slices.DeleteFunc(d.Any, match)
		d.None = slices.DeleteFunc(d.None, match)
		if len(d.Any)+len(d.None) == before {
			return nil, fmt.Errorf("disable: no signal %q", id)
		}
	}
	for _, s := range p.Add {
		if slices.ContainsFunc(d.Any, func(x Signal) bool { return x.ID == s.ID }) || slices.ContainsFunc(d.None, func(x Signal) bool { return x.ID == s.ID }) {
			return nil, fmt.Errorf("add: signal %q already exists", s.ID)
		}
		d.Any = append(d.Any, s)
	}
	if len(d.Any) == 0 {
		return nil, errors.New("no signal left in detect.any")
	}
	if set := p.Set; set != nil {
		if set.Name != "" {
			r.Name = set.Name
		}
		if set.Categories != nil {
			r.Categories = set.Categories
		}
		if set.Relations != nil {
			r.Relations = set.Relations
		}
		if set.Meta != nil {
			r.Meta = set.Meta
		}
	}
	return &r, nil
}

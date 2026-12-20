// SPDX-License-Identifier: GPL-3.0-only

package report

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
)

// DiffSchema identifies the JSON output of diff (spec §2.2).
const DiffSchema = "buhin-diff/v1"

type diffTech struct {
	ID      *string `json:"id"`
	Name    string  `json:"name"`
	Version *string `json:"version"`
}

type diffChange struct {
	ID         *string `json:"id"`
	Name       string  `json:"name"`
	OldVersion *string `json:"old_version"`
	NewVersion *string `json:"new_version"`
}

// Diff is the difference between two results of one target.
type Diff struct {
	Schema  string       `json:"schema"`
	Added   []diffTech   `json:"added"`
	Removed []diffTech   `json:"removed"`
	Changed []diffChange `json:"changed"`
}

// Empty reports whether there is no difference.
func (d *Diff) Empty() bool {
	return len(d.Added)+len(d.Removed)+len(d.Changed) == 0
}

// Compare compares technologies by id, or by name when there is none; a
// change in confidence alone is no difference (spec §2.2).
func Compare(old, new *Result) *Diff {
	key := func(t Technology) string {
		if t.ID != nil {
			return "id:" + *t.ID
		}
		return "name:" + t.Name
	}
	index := func(ts []Technology) map[string]Technology {
		m := make(map[string]Technology, len(ts))
		for _, t := range ts {
			m[key(t)] = t
		}
		return m
	}
	before, after := index(old.Technologies), index(new.Technologies)
	d := &Diff{Schema: DiffSchema, Added: []diffTech{}, Removed: []diffTech{}, Changed: []diffChange{}}
	for k, t := range after {
		o, ok := before[k]
		switch {
		case !ok:
			d.Added = append(d.Added, diffTech{t.ID, t.Name, t.Version})
		case !equalVersion(o.Version, t.Version):
			d.Changed = append(d.Changed, diffChange{t.ID, t.Name, o.Version, t.Version})
		}
	}
	for k, t := range before {
		if _, ok := after[k]; !ok {
			d.Removed = append(d.Removed, diffTech{t.ID, t.Name, t.Version})
		}
	}
	byName := func(a, b diffTech) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(deref(a.ID), deref(b.ID)))
	}
	slices.SortFunc(d.Added, byName)
	slices.SortFunc(d.Removed, byName)
	slices.SortFunc(d.Changed, func(a, b diffChange) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(deref(a.ID), deref(b.ID)))
	})
	return d
}

func equalVersion(a, b *string) bool { return deref(a) == deref(b) && (a == nil) == (b == nil) }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// WriteDiffText writes a difference as +, - and ~ lines.
func WriteDiffText(w io.Writer, d *Diff) error {
	var b strings.Builder
	version := func(v *string) string {
		if v == nil {
			return "(none)"
		}
		return Safe(*v)
	}
	for _, t := range d.Added {
		fmt.Fprintf(&b, "+ %s %s\n", Safe(t.Name), version(t.Version))
	}
	for _, t := range d.Removed {
		fmt.Fprintf(&b, "- %s %s\n", Safe(t.Name), version(t.Version))
	}
	for _, c := range d.Changed {
		fmt.Fprintf(&b, "~ %s %s -> %s\n", Safe(c.Name), version(c.OldVersion), version(c.NewVersion))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

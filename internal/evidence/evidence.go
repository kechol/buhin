// SPDX-License-Identifier: GPL-3.0-only

package evidence

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Mode is how evidence was obtained (spec §4.1).
type Mode string

const (
	Passive Mode = "passive"
	Assets  Mode = "assets"
	Render  Mode = "render"
	Active  Mode = "active"
)

// rank orders modes from the least to the most invasive, so that a duplicate
// observed in several modes keeps the least invasive one.
func (m Mode) rank() int {
	switch m {
	case Passive:
		return 0
	case Assets:
		return 1
	case Render:
		return 2
	default:
		return 3
	}
}

// Scope tells whether evidence belongs to the target's registrable domain.
type Scope string

const (
	FirstParty Scope = "first-party"
	ThirdParty Scope = "third-party"
)

// Evidence is one fact observed from a target (spec §5.1).
type Evidence struct {
	ID     string
	In     string
	Name   string
	Path   string
	Select string
	Attr   string
	Value  string
	URL    string
	Scope  Scope
	Mode   Mode
}

type record struct {
	ID     string  `json:"id"`
	In     string  `json:"in"`
	Name   *string `json:"name"`
	Path   *string `json:"path"`
	Select *string `json:"select"`
	Attr   *string `json:"attr,omitempty"`
	Value  *string `json:"value"`
	Body   string  `json:"body,omitempty"`
	URL    string  `json:"url"`
	Scope  Scope   `json:"scope"`
	Mode   Mode    `json:"mode"`
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// MarshalJSON writes the record of spec §5.1 with null for absent fields.
func (e Evidence) MarshalJSON() ([]byte, error) {
	return json.Marshal(e.record(""))
}

func (e Evidence) record(body string) record {
	r := record{
		ID: e.ID, In: e.In,
		Name: nullable(e.Name), Path: nullable(e.Path), Select: nullable(e.Select), Attr: nullable(e.Attr),
		URL: e.URL, Scope: e.Scope, Mode: e.Mode,
	}
	if body != "" {
		r.Body = body
	} else {
		r.Value = &e.Value
	}
	return r
}

// UnmarshalJSON reads a record; a value stored in bodies/ is filled in by the
// bundle reader.
func (e *Evidence) UnmarshalJSON(b []byte) error {
	var r record
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	*e = r.evidence()
	return nil
}

func (r record) evidence() Evidence {
	return Evidence{
		ID: r.ID, In: r.In, Name: deref(r.Name), Path: deref(r.Path), Select: deref(r.Select), Attr: deref(r.Attr),
		Value: deref(r.Value), URL: r.URL, Scope: r.Scope, Mode: r.Mode,
	}
}

// key is the identity used for deduplication and ID assignment.
func (e *Evidence) key() [6]string {
	return [6]string{e.In, e.Name, e.Path, e.Select, e.Attr, e.Value}
}

// Finalize redacts, deduplicates, sorts and numbers evidence. The IDs depend
// only on the set of evidence, never on the order it was collected in. A nil
// Redactor skips redaction, for evidence that was redacted already (cookie
// shapes are not idempotent).
func Finalize(items []Evidence, r *Redactor) []Evidence {
	out := make([]Evidence, len(items))
	for i, e := range items {
		if r != nil {
			e = r.Evidence(e)
		}
		out[i] = e
	}
	slices.SortFunc(out, func(a, b Evidence) int {
		ka, kb := a.key(), b.key()
		if c := slices.Compare(ka[:], kb[:]); c != 0 {
			return c
		}
		return cmp.Or(
			cmp.Compare(a.Scope, b.Scope),
			cmp.Compare(a.Mode.rank(), b.Mode.rank()),
			cmp.Compare(a.URL, b.URL),
		)
	})
	out = slices.CompactFunc(out, func(a, b Evidence) bool { return a.key() == b.key() })
	for i := range out {
		out[i].ID = fmt.Sprintf("e%d", i+1)
	}
	return out
}

// RegistrableDomain returns the registrable domain (eTLD+1) of a host, or
// the host itself for IP addresses and names without a public suffix.
func RegistrableDomain(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if net.ParseIP(host) != nil {
		return host
	}
	d, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return host
	}
	return d
}

// ScopeOf compares the registrable domain of rawURL with the target's.
func ScopeOf(targetDomain, rawURL string) Scope {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return FirstParty
	}
	if RegistrableDomain(u.Host) == targetDomain {
		return FirstParty
	}
	return ThirdParty
}

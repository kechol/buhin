// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"time"
)

// PackSchema identifies the pack format (spec §6.6).
const PackSchema = "buhin.pack/v1"

// Pack is the compiled rule set that scans read. Its rules are validated
// and patched when the pack is built, so loading skips schema validation.
type Pack struct {
	Schema     string           `json:"schema"`
	Version    string           `json:"version"`
	Built      string           `json:"built"`
	Sources    []Source         `json:"sources"`
	Licenses   map[string]int   `json:"licenses"`
	Checksum   string           `json:"checksum"`
	Categories Categories       `json:"categories"`
	Rules      []*Rule          `json:"rules"`
	Meta       map[string]*Meta `json:"meta"`
}

// BuildPack loads dir/categories.yaml and the rules of dir/imported,
// dir/own and dir/patches, layers them, and returns the pack. Every error
// is fatal: a pack is never built from rules that fail to load or apply.
// Rules in own/ must compile with RE2 (spec §6.3).
func BuildPack(dir, version string, built time.Time) (*Pack, error) {
	cats, err := LoadCategories(filepath.Join(dir, "categories.yaml"))
	if err != nil {
		return nil, err
	}
	var layers [][]*Rule
	for _, sub := range []string{"imported", "own", "patches"} {
		list, err := LoadDir(filepath.Join(dir, sub), cats)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		layers = append(layers, list)
	}
	if err := requireRE2(layers[1]); err != nil {
		return nil, err
	}
	list, err := Overlay(layers...)
	if err != nil {
		return nil, err
	}
	p := &Pack{
		Schema: PackSchema, Version: version, Built: built.UTC().Format(time.DateOnly),
		Licenses: map[string]int{}, Categories: cats, Meta: map[string]*Meta{},
	}
	for _, r := range list {
		if r.Patch != nil {
			return nil, fmt.Errorf("patch %s has no rule", r.ID)
		}
		c := *r
		if c.Meta != nil {
			p.Meta[c.ID] = c.Meta
			c.Meta = nil
		}
		c.Tests = nil
		p.Rules = append(p.Rules, &c)
		if prov := c.Provenance; prov != nil {
			p.Licenses[prov.License]++
			if prov.Source != nil && !slices.Contains(p.Sources, *prov.Source) {
				p.Sources = append(p.Sources, *prov.Source)
			}
		}
	}
	slices.SortFunc(p.Sources, func(a, b Source) int {
		return cmp.Or(strings.Compare(a.Repository, b.Repository), strings.Compare(a.Commit, b.Commit))
	})
	return p, nil
}

// requireRE2 rejects own rules whose regexes need the fallback engine.
func requireRE2(list []*Rule) error {
	var errs []error
	var check func(id string, sigs []Signal)
	check = func(id string, sigs []Signal) {
		for _, s := range sigs {
			if s.Regex != "" {
				if _, err := syntax.Parse(s.Regex, syntax.Perl); err != nil {
					errs = append(errs, fmt.Errorf("own rule %s#%s: regex must compile with RE2: %v", id, s.ID, err))
				}
			}
			check(id, s.All)
		}
	}
	for _, r := range list {
		if r.Detect != nil {
			check(r.ID, r.Detect.Any)
			check(r.ID, r.Detect.None)
		}
		if r.Patch != nil {
			check(r.ID, r.Patch.Add)
		}
	}
	return errors.Join(errs...)
}

// Encode returns the gzip-compressed JSON of the pack with its checksum,
// the SHA-256 of the JSON with an empty checksum field.
func (p *Pack) Encode() ([]byte, error) {
	sum, err := p.sum()
	if err != nil {
		return nil, err
	}
	c := *p
	c.Checksum = sum
	data, err := json.Marshal(&c)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (p *Pack) sum() (string, error) {
	c := *p
	c.Checksum = ""
	data, err := json.Marshal(&c)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:]), nil
}

// DecodePack reads a pack, verifies its schema and checksum, and puts the
// meta section back on the rules.
func DecodePack(gz []byte) (*Pack, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, fmt.Errorf("pack: %w", err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("pack: %w", err)
	}
	var p Pack
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("pack: %w", err)
	}
	if p.Schema != PackSchema {
		return nil, fmt.Errorf("pack: unsupported schema %q", p.Schema)
	}
	sum, err := p.sum()
	if err != nil {
		return nil, err
	}
	if sum != p.Checksum {
		return nil, errors.New("pack: checksum mismatch")
	}
	for _, r := range p.Rules {
		r.Meta = p.Meta[r.ID]
	}
	return &p, nil
}

// Newer reports whether pack version a is newer than b. Versions are
// dot-separated numbers (2026.12.21); a malformed version is never newer.
func Newer(a, b string) bool {
	pa, okA := versionParts(a)
	pb, okB := versionParts(b)
	if !okA {
		return false
	}
	if !okB {
		return true
	}
	return slices.Compare(pa, pb) > 0
}

func versionParts(v string) ([]int, bool) {
	var out []int
	for _, s := range strings.Split(v, ".") {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, len(out) > 0
}

// DefaultPackVersion is the date-based version of a pack built at t.
func DefaultPackVersion(t time.Time) string {
	t = t.UTC()
	return fmt.Sprintf("%d.%d.%d", t.Year(), t.Month(), t.Day())
}

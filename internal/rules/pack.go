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

// Layers are the rules of the repository layout: categories.yaml beside
// imported/, own/ and patches/, applied in that order.
type Layers struct {
	Categories Categories
	Imported   []*Rule
	Own        []*Rule
	Patches    []*Rule
}

// LayerDirs are the subdirectories of the repository layout, in order.
var LayerDirs = []string{"imported", "own", "patches"}

// LoadLayers loads the repository layout under dir. A missing layer
// directory is empty. Rules that fail to load are left out and their
// errors returned with the layers; only unreadable categories are fatal.
func LoadLayers(dir string) (*Layers, error) {
	cats, err := LoadCategories(filepath.Join(dir, "categories.yaml"))
	if err != nil {
		return nil, err
	}
	l := &Layers{Categories: cats}
	var errs []error
	for i, dst := range []*[]*Rule{&l.Imported, &l.Own, &l.Patches} {
		list, err := LoadDir(filepath.Join(dir, LayerDirs[i]), cats)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
		*dst = list
	}
	return l, errors.Join(errs...)
}

// Base is imported/ overlaid with own/: the rules patches apply to.
func (l *Layers) Base() ([]*Rule, error) { return Overlay(l.Imported, l.Own) }

// Full is every layer applied.
func (l *Layers) Full() ([]*Rule, error) { return Overlay(l.Imported, l.Own, l.Patches) }

// BuildPack builds the pack from the repository layout under dir. Every
// error is fatal: a pack is never built from rules that fail to load or
// apply, or from own rules that need the fallback engine (spec §6.3).
func BuildPack(dir, version string, built time.Time) (*Pack, error) {
	layers, err := LoadLayers(dir)
	if err != nil {
		return nil, err
	}
	for _, r := range layers.Own {
		if err := RequireRE2(r); err != nil {
			return nil, err
		}
	}
	cats := layers.Categories
	list, err := layers.Full()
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

// RequireRE2 rejects a rule whose regexes need the fallback engine, as
// own rules must not (spec §6.3). It uses the parser regexp.Compile uses.
func RequireRE2(r *Rule) error {
	var errs []error
	for _, s := range r.Signals() {
		if s.Regex != "" {
			if _, err := syntax.Parse(s.Regex, syntax.Perl); err != nil {
				errs = append(errs, fmt.Errorf("own rule %s#%s: regex must compile with RE2: %v", r.ID, s.ID, err))
			}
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

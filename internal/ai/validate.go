// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/kechol/buhin/internal/config"
)

// Answer is the response of spec §8.3.
type Answer struct {
	Detections []struct {
		Name        string   `json:"name"`
		Category    string   `json:"category"`
		Version     *string  `json:"version"`
		Certainty   string   `json:"certainty"`
		EvidenceIDs []string `json:"evidence_ids"`
		Reasoning   string   `json:"reasoning"`
	} `json:"detections"`
	Unknown []string `json:"unknown"`
}

// Claim is an accepted AI detection. When Existing is set, the rules
// already detected the technology and the claim only adds evidence to it.
type Claim struct {
	Name       string
	Category   string
	Version    string
	Confidence float64
	Evidence   []string
	Reasoning  string
	Existing   string
}

// Known is a technology the rules detected, for spotting duplicates.
type Known struct {
	ID   string
	Name string
}

// PackageChecker reports whether an npm package exists.
type PackageChecker interface {
	Exists(ctx context.Context, name string) (bool, error)
}

// Validate keeps the claims of answer that pass spec §8.4 and counts the
// others: every cited ID was sent and at least one is, the category
// exists, and a claim resting only on bundle fragments names a package
// that exists on npm. Confidence comes from certainty, capped for AI
// alone, and a version from AI alone keeps only its major number.
func Validate(ctx context.Context, raw json.RawMessage, sel *Selected, categories map[string]bool, known []Known, npm PackageChecker) (claims []Claim, discarded int, err error) {
	var a Answer
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrSchema, err)
	}
	byName := map[string]int{}
	for _, d := range a.Detections {
		name := strings.TrimSpace(d.Name)
		evidence, fragmentsOnly, ok := citedEvidence(d.EvidenceIDs, sel)
		conf, certain := certainty[d.Certainty]
		if !ok || !certain || name == "" || !categories[d.Category] {
			discarded++
			continue
		}
		if fragmentsOnly {
			// A name with no letters or digits has an empty slug, and the
			// registry's root answers for it.
			pkg := packageName(name)
			if exists, err := npm.Exists(ctx, pkg); pkg == "" || err != nil || !exists {
				discarded++
				continue
			}
		}
		c := Claim{Name: name, Category: d.Category, Confidence: min(conf, config.AIMaxConfidence), Evidence: evidence, Reasoning: d.Reasoning}
		if d.Version != nil {
			c.Version = majorVersion.FindString(*d.Version)
		}
		if k := slices.IndexFunc(known, func(k Known) bool { return strings.EqualFold(k.Name, name) || k.ID == slug(name) }); k >= 0 {
			c.Existing = known[k].ID
		}
		key := strings.ToLower(name)
		if i, ok := byName[key]; ok {
			claims[i].Evidence = mergeIDs(claims[i].Evidence, c.Evidence)
			claims[i].Confidence = max(claims[i].Confidence, c.Confidence)
			continue
		}
		byName[key] = len(claims)
		claims = append(claims, c)
	}
	return claims, discarded, nil
}

var certainty = map[string]float64{
	"high":   config.AICertaintyHigh,
	"medium": config.AICertaintyMedium,
	"low":    config.AICertaintyLow,
}

var majorVersion = regexp.MustCompile(`^\d+`)

// citedEvidence maps the cited item IDs back to evidence IDs. ok is false
// when nothing is cited or an ID was not sent; fragmentsOnly is true when
// every cited item is a bundle fragment.
func citedEvidence(ids []string, sel *Selected) (evidence []string, fragmentsOnly, ok bool) {
	if len(ids) == 0 {
		return nil, false, false
	}
	fragmentsOnly = true
	for _, id := range ids {
		src, sent := sel.Sources[id]
		if !sent {
			return nil, false, false
		}
		evidence = mergeIDs(evidence, src)
		fragmentsOnly = fragmentsOnly && sel.Fragments[id]
	}
	return evidence, fragmentsOnly, true
}

func mergeIDs(a, b []string) []string {
	for _, id := range b {
		if !slices.Contains(a, id) {
			a = append(a, id)
		}
	}
	return a
}

// slug turns a name into the form of a rule ID.
func slug(name string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// packageName is the npm package a library name most likely refers to: the
// name itself when it is a valid package name, else its slug.
func packageName(name string) string {
	if validPackage.MatchString(name) {
		return name
	}
	return slug(name)
}

var validPackage = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)

// NPMRegistry looks packages up in the npm registry; only the package
// name is sent.
type NPMRegistry struct {
	BaseURL string
	Client  *http.Client
}

// DefaultRegistry is the public npm registry.
var DefaultRegistry = &NPMRegistry{BaseURL: "https://registry.npmjs.org", Client: &http.Client{Timeout: config.AITimeout}}

func (r *NPMRegistry) Exists(ctx context.Context, name string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, r.BaseURL+"/"+url.PathEscape(name), nil)
	if err != nil {
		return false, err
	}
	resp, err := r.Client.Do(req)
	if err != nil {
		return false, err
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("npm registry: status %d", resp.StatusCode)
}

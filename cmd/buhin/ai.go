// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/kechol/buhin/internal/ai"
	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/report"
	"github.com/kechol/buhin/internal/rules"
)

// aiJudge is the AI step of judging (spec §8.2); scan uses one when --ai
// is given.
type aiJudge struct {
	settings   *config.AISettings
	categories []string
	dryRun     bool
	provider   ai.Provider
	// cache is nil with --no-cache.
	cache  *ai.Cache
	npm    ai.PackageChecker
	stderr io.Writer
	// mu keeps the dry-run output of parallel targets apart.
	mu sync.Mutex
}

// npmRegistry answers the npm lookups of validation; tests replace it to
// stay off the network.
var npmRegistry ai.PackageChecker = ai.DefaultRegistry

// newAIJudge loads the AI settings. Without usable settings it warns with
// the setup instructions and returns nil, so that only the rules judge;
// a dry run needs no provider and goes on with the default budget.
func newAIJudge(cats rules.Categories, dryRun, noCache bool, stderr io.Writer) *aiJudge {
	a := &aiJudge{categories: slices.Sorted(maps.Keys(cats)), dryRun: dryRun, npm: npmRegistry, stderr: stderr}
	s, err := config.LoadAI()
	if err == nil && !dryRun {
		a.provider, err = ai.NewProvider(s)
	}
	if err != nil {
		if !errors.Is(err, config.ErrAINotConfigured) {
			fmt.Fprintf(stderr, "warning: --ai: %v\n", err)
		} else if !dryRun {
			fmt.Fprintf(stderr, "warning: --ai: AI is not configured; %s\n", config.AISetupHint())
		}
		if !dryRun {
			return nil
		}
		s = &config.AISettings{MaxInputTokens: config.AIMaxInputTokens}
	}
	a.settings = s
	if !noCache {
		c := ai.DefaultCache()
		a.cache = &c
	}
	return a
}

// apply runs the AI step for one target on the judgment j of ev: it adds
// the accepted claims to j and records the evidence left unexplained. It
// returns the warnings and, when an LLM was asked, what the call cost. A
// failure only warns; the rules' judgment stands.
func (a *aiJudge) apply(ctx context.Context, input string, j *detect.Judgment, ev []evidence.Evidence) ([]string, *report.AI) {
	var names []string
	var known []ai.Known
	for _, d := range j.Technologies {
		names = append(names, d.Name)
		known = append(known, ai.Known{ID: d.ID, Name: d.Name})
	}
	sel := ai.Select(j.Unexplained, ev, a.settings.MaxInputTokens-ai.PromptTokens(names, a.categories))
	if a.dryRun {
		a.printDryRun(input, sel)
		return nil, nil
	}
	info := &report.AI{Model: a.settings.Model, PromptVersion: ai.PromptVersion}
	if len(sel.Items) == 0 {
		return nil, info
	}
	var warnings []string
	if sel.Dropped > 0 {
		warnings = append(warnings, fmt.Sprintf("AI: %d evidence items left out by the input limit", sel.Dropped))
	}
	req := ai.BuildRequest(a.settings.Model, sel, names, a.categories)
	resp, cached := ai.Response{}, false
	if a.cache != nil {
		resp, cached = a.cache.Get(req)
	}
	if !cached {
		var err error
		resp, err = ai.Complete(ctx, a.provider, req)
		info.InputTokens, info.OutputTokens = resp.InputTokens, resp.OutputTokens
		if err != nil {
			return append(warnings, fmt.Sprintf("AI judgment failed: %v", err)), info
		}
		if a.cache != nil {
			a.cache.Put(req, resp)
		}
	} else {
		info.InputTokens, info.OutputTokens, info.Cached = resp.InputTokens, resp.OutputTokens, true
	}
	cats := map[string]bool{}
	for _, c := range a.categories {
		cats[c] = true
	}
	claims, discarded, err := ai.Validate(ctx, resp.JSON, sel, cats, known, a.npm)
	if err != nil {
		return append(warnings, fmt.Sprintf("AI judgment failed: %v", err)), info
	}
	if discarded > 0 {
		warnings = append(warnings, fmt.Sprintf("AI: %d claims discarded by validation", discarded))
	}
	mergeClaims(j, ev, claims)
	return warnings, info
}

// mergeClaims adds accepted claims to the judgment (spec §8.2 step 5): a
// claim for a technology the rules detected joins its combination, any
// other becomes a detection with source ai. The unexplained evidence is
// then what neither the rules nor AI cite.
func mergeClaims(j *detect.Judgment, ev []evidence.Evidence, claims []ai.Claim) {
	scope := map[string]evidence.Scope{}
	for _, x := range ev {
		scope[x.ID] = x.Scope
	}
	for _, c := range claims {
		var refs []detect.Ref
		for _, id := range c.Evidence {
			refs = append(refs, detect.Ref{ID: id})
		}
		if i := slices.IndexFunc(j.Technologies, func(d detect.Detection) bool { return c.Existing != "" && d.ID == c.Existing }); i >= 0 {
			d := &j.Technologies[i]
			d.Confidence = math.Round((1-(1-d.Confidence)*(1-c.Confidence))*1e4) / 1e4
			for _, r := range refs {
				if !slices.ContainsFunc(d.Refs, func(x detect.Ref) bool { return x.ID == r.ID }) {
					d.Refs = append(d.Refs, r)
				}
			}
			continue
		}
		d := detect.Detection{
			Name: c.Name, Categories: []string{c.Category}, Version: c.Version, Confidence: c.Confidence,
			Source: detect.SourceAI, Scope: evidence.ThirdParty, Refs: refs, Reason: c.Reasoning,
		}
		if slices.ContainsFunc(c.Evidence, func(id string) bool { return scope[id] == evidence.FirstParty }) {
			d.Scope = evidence.FirstParty
		}
		j.Technologies = append(j.Technologies, d)
	}
	detect.SortDetections(j.Technologies)
	j.Unexplain(ev)
}

func (a *aiJudge) printDryRun(input string, sel *ai.Selected) {
	var b strings.Builder
	fmt.Fprintf(&b, "--ai --dry-run: %s: %d evidence items, about %d input tokens", report.Safe(input), len(sel.Items), sel.Tokens)
	if sel.Dropped > 0 {
		fmt.Fprintf(&b, ", %d left out by the budget of %d", sel.Dropped, a.settings.MaxInputTokens)
	}
	b.WriteString("\n")
	for _, it := range sel.Items {
		fmt.Fprintf(&b, "  %s | %s | %s\n", it.ID, it.In, it.Text)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	fmt.Fprint(a.stderr, b.String())
}

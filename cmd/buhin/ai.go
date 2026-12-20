// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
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
	stderr     io.Writer
	// mu keeps the dry-run output of parallel targets apart.
	mu sync.Mutex
}

// newAIJudge loads the AI settings. Without usable settings it warns with
// the setup instructions and returns nil, so that only the rules judge;
// a dry run needs no provider and goes on with the default budget.
func newAIJudge(cats rules.Categories, dryRun bool, stderr io.Writer) *aiJudge {
	s, err := config.LoadAI()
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
	return &aiJudge{settings: s, categories: slices.Sorted(maps.Keys(cats)), dryRun: dryRun, stderr: stderr}
}

// apply runs the AI step for one target on the judgment j of ev.
func (a *aiJudge) apply(input string, j *detect.Judgment, ev []evidence.Evidence) {
	var known []string
	for _, d := range j.Technologies {
		known = append(known, d.Name)
	}
	sel := ai.Select(j.Unexplained, ev, a.settings.MaxInputTokens-ai.PromptTokens(known, a.categories))
	if a.dryRun {
		a.printDryRun(input, sel)
	}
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

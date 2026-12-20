// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kechol/buhin/internal/ai"
	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/report"
	"github.com/kechol/buhin/internal/rules"
	"github.com/spf13/cobra"
)

// proposedDir holds rules proposed by AI until review approves them.
func proposedDir() string { return filepath.Join(config.UserRulesDir(), "proposed") }

func newRulesProposeCmd(s *streams) *cobra.Command {
	var negatives []string
	cmd := &cobra.Command{
		Use:   "propose <bundle>",
		Short: "Have AI propose rules from a bundle's unexplained evidence",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPropose(cmd.Context(), args[0], negatives, s)
		},
	}
	cmd.Flags().StringArrayVar(&negatives, "negative", nil, "a directory of unrelated bundles a proposal must not match (repeatable); ./testdata is used when present")
	return cmd
}

// runPropose identifies the technologies of a bundle's unexplained
// evidence and has AI write a rule for each new one; rules that pass the
// checks of spec §8.7 go to the proposed directory.
func runPropose(ctx context.Context, bundle string, negativeDirs []string, s *streams) error {
	if ctx == nil {
		ctx = context.Background()
	}
	b, err := evidence.Read(bundle)
	if err != nil {
		return &exitError{code: exitUsage, err: err}
	}
	rs, err := loadRules()
	if err != nil {
		return err
	}
	aj := newAIJudge(rs.categories, false, false, s.err)
	if aj == nil {
		return &exitError{code: exitUsage, err: errors.New("rules propose needs AI")}
	}
	for _, d := range negativeDirs {
		if _, err := os.Stat(d); err != nil {
			return &exitError{code: exitUsage, err: fmt.Errorf("--negative: %w", err)}
		}
	}
	if _, err := os.Stat("testdata"); err == nil {
		negativeDirs = append(negativeDirs, "testdata")
	}
	ev, j, _ := ruleJudgment(b, rs)
	known := knownOf(j)
	sel := aj.selectFor(known, j, ev)
	claims, warnings, _, err := aj.identify(ctx, known, sel)
	for _, w := range warnings {
		fmt.Fprintf(s.err, "warning: %s\n", report.Safe(w))
	}
	if err != nil {
		return &exitError{code: exitPartial, err: fmt.Errorf("AI identification failed: %s", report.Safe(err.Error()))}
	}
	claims = slices.DeleteFunc(claims, func(c ai.Claim) bool { return c.Existing != "" })
	if len(claims) == 0 {
		fmt.Fprintln(s.out, "no technology beyond the rules was identified")
		return nil
	}
	negatives, err := negativeBundles(negativeDirs, bundle, rs)
	if err != nil {
		return &exitError{code: exitUsage, err: err}
	}
	for _, c := range claims {
		name := report.Safe(c.Name)
		path, err := aj.propose(ctx, bundle, c, sel, ev, negatives, rs)
		if err != nil {
			fmt.Fprintf(s.out, "rejected %s: %s\n", name, report.Safe(err.Error()))
			continue
		}
		fmt.Fprintf(s.out, "proposed %s: %s\n", name, path)
	}
	return nil
}

// propose has AI write a rule for claim c, checks it and saves it. The
// saved file starts with comments that tell review what the rule came from
// and which checks it passed.
func (a *aiJudge) propose(ctx context.Context, bundle string, c ai.Claim, sel *ai.Selected, ev []evidence.Evidence, negatives map[string][]evidence.Evidence, rs *loadedRules) (string, error) {
	resp, err := ai.Complete(ctx, a.provider, ai.BuildProposeRequest(a.settings.Model, c, sel, a.categories))
	if err != nil {
		return "", err
	}
	r, err := ai.ProposalRule(resp.JSON)
	if err != nil {
		return "", err
	}
	for _, cat := range r.Categories {
		if !a.categorySet[cat] {
			return "", fmt.Errorf("unknown category %q", cat)
		}
	}
	if rs.engine.Rule(r.ID) != nil {
		return "", fmt.Errorf("a rule %q already exists", r.ID)
	}
	if err := ai.CheckProposal(r, ev, negatives); err != nil {
		return "", err
	}
	body, err := rules.Format(r)
	if err != nil {
		return "", err
	}
	var head strings.Builder
	fmt.Fprintf(&head, "# Proposed by AI for %s from the bundle %s.\n# Evidence:\n", report.Safe(c.Name), report.Safe(bundle))
	for _, it := range ai.CitedItems(c, sel) {
		fmt.Fprintf(&head, "#   %s | %s | %s\n", it.ID, it.In, it.Text)
	}
	negative := fmt.Sprintf("matches none of %d unrelated bundles", len(negatives))
	if len(negatives) == 0 {
		negative = "no unrelated bundles to check"
	}
	fmt.Fprintf(&head, "# Checks passed: schema, RE2, matches the bundle, %s, literal length.\n", negative)
	data := append([]byte(head.String()), body...)
	if err := os.MkdirAll(proposedDir(), 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(proposedDir(), r.ID+".yaml")
	return path, os.WriteFile(path, data, 0o644)
}

// negativeBundles reads every bundle under dirs except the one proposals
// come from, as the evidence judging would see.
func negativeBundles(dirs []string, exclude string, rs *loadedRules) (map[string][]evidence.Evidence, error) {
	skip, _ := filepath.Abs(exclude)
	out := map[string][]evidence.Evidence{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() || !evidence.IsBundle(p) {
				return err
			}
			if abs, _ := filepath.Abs(p); abs == skip {
				return filepath.SkipDir
			}
			b, err := evidence.Read(p)
			if err != nil {
				return fmt.Errorf("negative bundle %s: %w", p, err)
			}
			ev, _ := bundleEvidence(b, rs)
			out[p] = evidence.Finalize(ev, nil)
			return filepath.SkipDir
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

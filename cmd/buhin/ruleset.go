// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"fmt"
	"path/filepath"

	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/rules"
)

// ruleset is the compiled rules of a run and their version for results.
type ruleset struct {
	engine   *detect.Engine
	version  string
	warnings []string
}

// loadRuleset loads the rules a scan judges with. It is a variable so tests
// can supply rules.
var loadRuleset = loadUserRules

// loadUserRules reads the user rules (spec §6.6), not proposed/. Rules that
// fail to load are skipped with a warning, so one broken file does not stop
// a scan. Until a pack is embedded there are no categories to check against,
// and patches have no rule to apply to.
func loadUserRules() (*ruleset, error) {
	rs := &ruleset{version: "none"}
	paths, err := filepath.Glob(filepath.Join(config.UserRulesDir(), "*.yaml"))
	if err != nil {
		return nil, err
	}
	var list []*rules.Rule
	for _, p := range paths {
		r, err := rules.LoadFile(p, nil)
		if err != nil {
			rs.warnings = append(rs.warnings, fmt.Sprintf("user rule skipped: %v", err))
			continue
		}
		if r.Patch != nil {
			rs.warnings = append(rs.warnings, fmt.Sprintf("user patch %s skipped: no rule %q to apply it to", p, r.ID))
			continue
		}
		list = append(list, r)
	}
	if len(list) > 0 {
		rs.version = "user"
	}
	rs.engine = detect.NewEngine(list)
	return rs, nil
}

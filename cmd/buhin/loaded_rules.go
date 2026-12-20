// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/rules"
	rulepack "github.com/kechol/buhin/rules"
)

// loadedRules is the compiled rules of a run and their version for results.
type loadedRules struct {
	engine     *detect.Engine
	categories rules.Categories
	version    string
	warnings   []string
}

// loadRules loads the rules a scan judges with. It is a variable so tests
// can supply rules.
var loadRules = loadPackRules

// packPath is where `rules update` places a downloaded pack.
func packPath() string { return filepath.Join(config.DataDir(), "pack.json.gz") }

// loadPack returns the pack to use (spec §6.6): the downloaded pack when it
// is newer than the embedded one, otherwise the embedded pack. source says
// which one it is.
func loadPack() (p *rules.Pack, source string, warnings []string, err error) {
	p, err = rules.DecodePack(rulepack.Pack)
	if err != nil {
		return nil, "", nil, fmt.Errorf("embedded %w", err)
	}
	source = "embedded"
	data, err := os.ReadFile(packPath())
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		warnings = append(warnings, fmt.Sprintf("downloaded pack not read: %v", err))
	default:
		dp, err := rules.DecodePack(data)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("downloaded pack ignored: %v", err))
		} else if rules.Newer(dp.Version, p.Version) {
			p, source = dp, packPath()
		}
	}
	return p, source, warnings, nil
}

// loadPackRules layers the user rules (spec §6.5) on the pack. User rules
// that fail to load or apply are skipped with a warning, so one broken file
// does not stop a scan.
func loadPackRules() (*loadedRules, error) {
	p, _, warnings, err := loadPack()
	if err != nil {
		return nil, err
	}
	rs := &loadedRules{version: p.Version, categories: p.Categories, warnings: warnings}
	if built, err := time.Parse(time.DateOnly, p.Built); err == nil && time.Since(built) >= config.PackStaleAfter {
		rs.warnings = append(rs.warnings, fmt.Sprintf("rule pack %s was built on %s; run `buhin rules update`", p.Version, p.Built))
	}
	paths, err := filepath.Glob(filepath.Join(config.UserRulesDir(), "*.yaml"))
	if err != nil {
		return nil, err
	}
	var user []*rules.Rule
	for _, path := range paths {
		r, err := rules.LoadFile(path, p.Categories)
		if err != nil {
			rs.warnings = append(rs.warnings, fmt.Sprintf("user rule skipped: %v", err))
			continue
		}
		user = append(user, r)
	}
	list, err := rules.Overlay(p.Rules, user)
	if err != nil {
		rs.warnings = append(rs.warnings, fmt.Sprintf("user rules: %v", err))
	}
	if len(user) > 0 {
		rs.version += "+user"
	}
	rs.engine = detect.NewEngine(list)
	rs.warnings = append(rs.warnings, rs.engine.Warnings()...)
	return rs, nil
}

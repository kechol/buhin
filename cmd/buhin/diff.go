// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/kechol/buhin/internal/report"
)

// readResult reads a file holding the --json output of one target.
func readResult(path string) (*report.Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var r report.Result
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if dec.More() {
		return nil, fmt.Errorf("%s holds more than one result; diff compares one target", path)
	}
	if r.Schema != report.Schema {
		return nil, fmt.Errorf("%s is not a %s result", path, report.Schema)
	}
	return &r, nil
}

// runDiff writes the difference of two result files; any failure exits
// with 2 and a difference with 1 (spec §2.2).
func runDiff(oldPath, newPath string, asJSON bool, s *streams) error {
	d, err := diffFiles(oldPath, newPath, asJSON, s)
	if err != nil {
		return &exitError{code: exitUsage, err: err}
	}
	if !d.Empty() {
		return &exitError{code: exitPartial}
	}
	return nil
}

func diffFiles(oldPath, newPath string, asJSON bool, s *streams) (*report.Diff, error) {
	old, err := readResult(oldPath)
	if err != nil {
		return nil, err
	}
	cur, err := readResult(newPath)
	if err != nil {
		return nil, err
	}
	d := report.Compare(old, cur)
	if asJSON {
		return d, report.WriteDiffJSON(s.out, d)
	}
	return d, report.WriteDiffText(s.out, d)
}

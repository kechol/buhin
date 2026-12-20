// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kechol/buhin/internal/rules/wappalyzer"
	"github.com/spf13/cobra"
)

func newRulesImportCmd(s *streams) *cobra.Command {
	var from, out, categories, commit string
	cmd := &cobra.Command{
		Use:    "import <dir>",
		Short:  "Convert Wappalyzer-format rules to the buhin format (maintainers)",
		Args:   exactArgs(1),
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if from != "wappalyzer" {
				return usageError("--from must be wappalyzer")
			}
			if out == "" {
				return usageError("--out is required")
			}
			if categories == "" {
				categories = filepath.Join(filepath.Dir(filepath.Clean(out)), "categories.yaml")
			}
			if commit == "" {
				c, err := exec.Command("git", "-C", args[0], "rev-parse", "HEAD").Output()
				if err != nil {
					return usageError("--commit is required when %s is not a git checkout", args[0])
				}
				commit = strings.TrimSpace(string(c))
			}
			res, err := wappalyzer.Convert(args[0], commit)
			if err != nil {
				return err
			}
			if err := wappalyzer.Write(res, out, categories); err != nil {
				return err
			}
			stats, err := json.MarshalIndent(res.Stats, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintln(s.out, string(stats))
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&from, "from", "", "source format (wappalyzer)")
	f.StringVar(&out, "out", "", "directory for the converted rules and _quarantine.json")
	f.StringVar(&categories, "categories", "", "path of the generated categories.yaml (default: categories.yaml next to --out)")
	f.StringVar(&commit, "commit", "", "upstream commit recorded in provenance (default: HEAD of <dir>)")
	return cmd
}

// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"fmt"
	"os"
	"time"

	"github.com/kechol/buhin/internal/rules"
	"github.com/spf13/cobra"
)

func newRulesBuildCmd(s *streams) *cobra.Command {
	var out, ver string
	cmd := &cobra.Command{
		Use:    "build <rules-dir>",
		Short:  "Validate rules and compile them into a pack (maintainers)",
		Args:   exactArgs(1),
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if out == "" {
				return usageError("--out is required")
			}
			now := time.Now()
			if ver == "" {
				ver = rules.DefaultPackVersion(now)
			}
			p, err := rules.BuildPack(args[0], ver, now)
			if err != nil {
				return err
			}
			data, err := p.Encode()
			if err != nil {
				return err
			}
			if err := os.WriteFile(out, data, 0o644); err != nil {
				return err
			}
			fmt.Fprintf(s.out, "pack %s: %d rules, %d bytes, licenses %v\n", ver, len(p.Rules), len(data), p.Licenses)
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "path of the pack to write")
	cmd.Flags().StringVar(&ver, "version", "", "pack version (default: the build date, YYYY.M.D)")
	return cmd
}

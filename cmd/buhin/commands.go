// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func newDiffCmd(s *streams) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "diff <old.json> <new.json>",
		Short: "Output the difference between two results",
		Args:  exactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return notImplemented("diff")
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output the difference as JSON")
	return cmd
}

func newRulesCmd(s *streams) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rules <subcommand>",
		Short: "Update, check and show rules; AI-assisted proposal and review",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	sub := func(use, short string, args cobra.PositionalArgs, hidden bool) *cobra.Command {
		name := strings.Fields(use)[0]
		return &cobra.Command{
			Use:    use,
			Short:  short,
			Args:   args,
			Hidden: hidden,
			RunE: func(cmd *cobra.Command, args []string) error {
				return notImplemented("rules " + name)
			},
		}
	}
	cmd.AddCommand(
		sub("update", "Fetch the latest distributed pack and verify its checksum", noArgs, false),
		sub("check [path...]", "Format rules, check schemas and regular expressions, and run tests", cobra.ArbitraryArgs, false),
		sub("show <id>", "Show a technology's rule definition (after patches) and its origin", exactArgs(1), false),
		sub("propose <bundle>", "Have AI propose rules from a bundle's unexplained evidence", exactArgs(1), false),
		sub("review", "Approve, edit or reject validated proposals one by one", noArgs, false),
		newRulesImportCmd(s),
		newRulesBuildCmd(s),
	)
	return cmd
}

func newMCPCmd(s *streams) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Start as an MCP server (stdio)",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return notImplemented("mcp")
		},
	}
}

func newDoctorCmd(s *streams) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose the browser, the rule pack and the LLM configuration",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return notImplemented("doctor")
		},
	}
}

func newVersionCmd(s *streams) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Show the version of buhin and of the rule pack",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := fmt.Fprintf(s.out, "buhin %s\n", version); err != nil {
				return err
			}
			p, source, _, err := loadPack()
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(s.out, "rules %s (built %s, %d rules, %s)\n", p.Version, p.Built, len(p.Rules), source)
			return err
		},
	}
}

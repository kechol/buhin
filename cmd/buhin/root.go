// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"io"
	"slices"

	"github.com/spf13/cobra"
)

type streams struct {
	in       io.Reader
	out, err io.Writer
}

func newRootCmd(stdin io.Reader, stdout, stderr io.Writer) *cobra.Command {
	s := &streams{in: stdin, out: stdout, err: stderr}
	root := &cobra.Command{
		Use:   "buhin <target>...",
		Short: "Identify the technologies a website uses from external access alone",
		Long: "buhin identifies the technologies a website uses from external access alone.\n\n" +
			"`buhin <target>` is shorthand for `buhin scan <target>`.",
		SilenceUsage:      true,
		SilenceErrors:     true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return usageError("%v", err)
	})
	root.AddCommand(
		newScanCmd(s),
		newDiffCmd(s),
		newRulesCmd(s),
		newMCPCmd(s),
		newDoctorCmd(s),
		newVersionCmd(s),
	)
	return root
}

// routeArgs turns `buhin <target>` into `buhin scan <target>`: anything that
// is not a subcommand or a help request is a scan.
func routeArgs(root *cobra.Command, args []string) []string {
	if len(args) == 0 {
		return args
	}
	first := args[0]
	if slices.Contains([]string{"help", "-h", "--help"}, first) {
		return args
	}
	for _, c := range root.Commands() {
		if c.Name() == first || slices.Contains(c.Aliases, first) {
			return args
		}
	}
	return append([]string{"scan"}, args...)
}

// exactArgs is cobra.ExactArgs reported as a usage error.
func exactArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != n {
			return usageError("%s takes %d argument(s), got %d", cmd.CommandPath(), n, len(args))
		}
		return nil
	}
}

// noArgs is cobra.NoArgs reported as a usage error.
func noArgs(cmd *cobra.Command, args []string) error {
	return exactArgs(0)(cmd, args)
}

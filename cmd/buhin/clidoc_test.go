// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const cliReferencePath = "../../docs/cli.md"

// cellEscaper keeps flag descriptions such as <dir>/<host>/ from being read
// as HTML or as column separators inside a Markdown table.
var cellEscaper = strings.NewReplacer("<", "&lt;", ">", "&gt;", "|", `\|`)

// TestCLIReference keeps docs/cli.md equal to the command definitions;
// `go test ./cmd/buhin -run TestCLIReference -update` rewrites it.
func TestCLIReference(t *testing.T) {
	got := cliReference(newRootCmd(nil, io.Discard, io.Discard))
	if *update {
		if err := os.WriteFile(cliReferencePath, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(cliReferencePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Fatal("docs/cli.md is out of date; run go test ./cmd/buhin -run TestCLIReference -update")
	}
}

func cliReference(root *cobra.Command) string {
	var b strings.Builder
	b.WriteString("# Command reference\n\n")
	b.WriteString("<!-- Generated from the command definitions by `go test ./cmd/buhin -run TestCLIReference -update`. Do not edit. -->\n\n")
	b.WriteString("Every command and flag of `buhin`. How to use them together is in [the user manual](usage.md); exact behavior is in [the specification](spec.md).\n\n")
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Hidden || c.Name() == "help" {
			return
		}
		writeCommand(&b, c)
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	return b.String()
}

func writeCommand(b *strings.Builder, c *cobra.Command) {
	fmt.Fprintf(b, "## %s\n\n", c.CommandPath())
	desc := c.Long
	if desc == "" {
		desc = c.Short
	}
	fmt.Fprintf(b, "%s\n\n", strings.TrimSpace(desc))
	if c.Runnable() {
		fmt.Fprintf(b, "```text\n%s\n```\n\n", c.UseLine())
	}
	var rows []string
	c.NonInheritedFlags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" {
			return
		}
		name, usage := pflag.UnquoteUsage(f)
		flag := "`--" + f.Name
		if name != "" {
			flag += " " + name
		}
		flag += "`"
		if f.Shorthand != "" {
			flag = "`-" + f.Shorthand + "`, " + flag
		}
		def := ""
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "[]" {
			def = "`" + f.DefValue + "`"
		}
		rows = append(rows, fmt.Sprintf("| %s | %s | %s |", flag, def, cellEscaper.Replace(usage)))
	})
	if len(rows) > 0 {
		b.WriteString("| Flag | Default | Meaning |\n| --- | --- | --- |\n")
		b.WriteString(strings.Join(rows, "\n"))
		b.WriteString("\n\n")
	}
}

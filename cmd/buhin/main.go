// SPDX-License-Identifier: GPL-3.0-only

// Command buhin identifies the technologies a website uses from external
// access alone.
package main

import (
	"io"
	"os"
)

// version is set at release time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run executes the command line and returns the exit code (spec §2.1).
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRootCmd(stdin, stdout, stderr)
	root.SetArgs(routeArgs(root, args))
	return exitCode(root.Execute(), stderr)
}

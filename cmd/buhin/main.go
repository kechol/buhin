// SPDX-License-Identifier: GPL-3.0-only

// Command buhin identifies the technologies a website uses from external
// access alone.
package main

import (
	"fmt"
	"os"
)

// version is set at release time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Printf("buhin %s\n", version)
		return
	}
	fmt.Fprintln(os.Stderr, "usage: buhin version")
	os.Exit(2)
}

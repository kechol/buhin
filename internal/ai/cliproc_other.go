// SPDX-License-Identifier: GPL-3.0-only

//go:build !unix

package ai

import "os/exec"

// ownGroup leaves the CLI in buhin's group: stopping it stops only its own
// process (spec §8.6).
func ownGroup(*exec.Cmd) {}

func relayInterrupts(*exec.Cmd) func() { return func() {} }

// SPDX-License-Identifier: GPL-3.0-only

//go:build unix

package ai

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// ownGroup starts the CLI in a process group of its own, so that stopping
// it also stops any process it started, such as a tool's (spec §8.6).
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd) }
}

func killGroup(cmd *exec.Cmd) error {
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

// relayInterrupts covers the signals that the terminal no longer delivers
// to the CLI's own group: on an interrupt or termination it stops the
// group and raises the signal again, so that buhin ends as it would
// without the CLI. The returned function ends the relay.
func relayInterrupts(cmd *exec.Cmd) func() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-ch:
			killGroup(cmd)
			signal.Stop(ch)
			syscall.Kill(os.Getpid(), sig.(syscall.Signal))
		case <-done:
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
	}
}

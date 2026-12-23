// SPDX-License-Identifier: GPL-3.0-only

//go:build unix

package ai

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Stopping the CLI at a tool call also stops a process the CLI started,
// which keeps running if only the CLI is stopped (spec §8.6).
func TestCLIProviderStopsChildren(t *testing.T) {
	rec := fakeCLI(t, "codex", "codex-tool.jsonl", 0,
		`sleep 30 & echo $! > "$REC/child"; cat "$EVENTS"; wait`)
	_, err := Complete(context.Background(), cliProviderFor(t, "codex", "m"), testRequest())
	if !errors.Is(err, errToolCall) {
		t.Fatalf("error %v, want a rejected tool call", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(readRec(t, rec, "child")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for syscall.Kill(pid, 0) == nil {
		select {
		case <-ctx.Done():
			t.Fatalf("the child %d still runs after the CLI was stopped", pid)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

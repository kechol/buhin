// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/kechol/buhin/internal/collect"
	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/mcp"
	"github.com/kechol/buhin/internal/report"
	"github.com/kechol/buhin/internal/scan"
	"github.com/spf13/cobra"
)

func newMCPCmd(s *streams) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Start as an MCP server (stdio)",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			return runMCP(ctx, s)
		},
	}
}

// runMCP serves the scan tool on stdin and stdout; notices go to stderr,
// since stdout carries the protocol. Through MCP there is no --active and
// no AI, and private destinations are always refused (spec §2.4).
func runMCP(ctx context.Context, s *streams) error {
	rs, err := loadRules()
	if err != nil {
		return err
	}
	for _, w := range rs.Warnings {
		fmt.Fprintf(s.err, "warning: %s\n", w)
	}
	scanFn, closeScan := mcpScanner(rs, collect.HTTPOptions{Version: version, Resolver: hostResolver}, s.err)
	defer closeScan()
	return mcp.Serve(ctx, version, scanFn, s.in, s.out)
}

// mcpScanner scans one target as `scan --json` would with the given HTTP
// options and the default timeout.
func mcpScanner(rs *scan.Rules, hopts collect.HTTPOptions, stderr io.Writer) (scanFn mcp.ScanFunc, closeScan func()) {
	sc := scan.NewScanner(rs, hopts, stderr)
	// The input is always collected, never read as a bundle directory, so
	// a client cannot make the server read local files.
	scanFn = func(ctx context.Context, input string, render bool) ([]byte, error) {
		start := time.Now()
		b, err := sc.Collect(ctx, input, scan.Options{Render: render, Timeout: config.TargetTimeout, Version: version})
		if err != nil {
			return nil, err
		}
		r := scan.Judge(ctx, b, rs, nil, nil)
		r.Input = evidence.NewRedactor(nil).Text(input)
		r.Elapsed = time.Since(start)
		var out bytes.Buffer
		if err := report.WriteJSON(&out, r); err != nil {
			return nil, err
		}
		return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
	}
	return scanFn, sc.Close
}

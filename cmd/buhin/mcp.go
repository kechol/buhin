// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/kechol/buhin/internal/collect"
	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/mcp"
	"github.com/kechol/buhin/internal/report"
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
	for _, w := range rs.warnings {
		fmt.Fprintf(s.err, "warning: %s\n", w)
	}
	scan, closeScan := mcpScanner(rs, collect.HTTPOptions{Version: version, Resolver: hostResolver}, s.err)
	defer closeScan()
	return mcp.Serve(ctx, version, scan, io.NopCloser(s.in), nopWriteCloser{s.out})
}

// mcpScanner scans one target as `scan --json` would with the given HTTP
// options and the default timeout.
func mcpScanner(rs *loadedRules, hopts collect.HTTPOptions, stderr io.Writer) (scan mcp.ScanFunc, closeScan func()) {
	dnsClient, dnsErr := collect.SystemDNS()
	fetcher := collect.NewFetcher(hopts)
	plain := collect.Options{Fetcher: fetcher, DNS: dnsClient, DNSError: dnsErr}
	browser := collect.NewBrowser(fetcher, stderr)
	rendered := plain
	rendered.Browser, rendered.Globals, rendered.DOMQueries = browser, rs.engine.GlobalPaths(), rs.engine.DOMQueries()
	scan = func(ctx context.Context, input string, render bool) ([]byte, error) {
		target, err := collect.NormalizeTarget(input)
		if err != nil {
			return nil, err
		}
		o := &scanOptions{render: render, timeout: config.TargetTimeout}
		copts := plain
		if render {
			copts = rendered
		}
		r := o.scanOne(ctx, target, "", rs, copts, nil, io.Discard)
		r.Input = evidence.NewRedactor(nil).Text(input)
		var b bytes.Buffer
		if err := report.WriteJSON(&b, r); err != nil {
			return nil, err
		}
		return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
	}
	return scan, browser.Close
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

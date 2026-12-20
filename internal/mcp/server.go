// SPDX-License-Identifier: GPL-3.0-only

// Package mcp serves buhin's scan as an MCP tool over stdio (spec §2.4).
package mcp

import (
	"context"
	"io"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ScanFunc scans one target and returns the result as `scan --json` writes
// it. An error means the arguments were rejected before any scan.
type ScanFunc func(ctx context.Context, url string, render bool) ([]byte, error)

// ScanArgs are the arguments of the scan tool.
type ScanArgs struct {
	URL    string `json:"url" jsonschema:"the URL or host name to scan"`
	Render bool   `json:"render,omitempty" jsonschema:"run JavaScript in a headless browser (default false)"`
}

const scanDescription = "Identify the technologies of a website (frameworks, CMS, CDN, analytics, SaaS) from its responses, " +
	"with the evidence behind each. Returns buhin's JSON result (schema buhin/v1). Private and local addresses are refused."

// NewServer returns a server with the scan tool.
func NewServer(version string, scan ScanFunc) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "buhin", Version: version}, nil)
	sdk.AddTool(s, &sdk.Tool{Name: "scan", Description: scanDescription},
		func(ctx context.Context, _ *sdk.CallToolRequest, args ScanArgs) (*sdk.CallToolResult, any, error) {
			out, err := scan(ctx, args.URL, args.Render)
			if err != nil {
				return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: err.Error()}}}, nil, nil
			}
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(out)}}}, nil, nil
		})
	return s
}

// Serve runs the server on in and out until the client disconnects or ctx
// ends. It does not close them.
func Serve(ctx context.Context, version string, scan ScanFunc, in io.Reader, out io.Writer) error {
	return NewServer(version, scan).Run(ctx, &sdk.IOTransport{Reader: io.NopCloser(in), Writer: nopWriteCloser{out}})
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

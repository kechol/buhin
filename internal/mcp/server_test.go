// SPDX-License-Identifier: GPL-3.0-only

package mcp

import (
	"context"
	"errors"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestScanTool(t *testing.T) {
	var got ScanArgs
	scan := func(_ context.Context, url string, render bool) ([]byte, error) {
		got = ScanArgs{URL: url, Render: render}
		if url == "bad" {
			return nil, errors.New("rejected")
		}
		return []byte(`{"schema":"buhin/v1"}`), nil
	}
	ctx := context.Background()
	st, ct := sdk.NewInMemoryTransports()
	go NewServer("test", scan).Run(ctx, st)
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "client"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "scan" {
		t.Fatalf("tools %+v, %v", tools, err)
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "scan", Arguments: map[string]any{"url": "example.com", "render": true}})
	if err != nil || res.IsError || res.Content[0].(*sdk.TextContent).Text != `{"schema":"buhin/v1"}` {
		t.Fatalf("result %+v, %v", res, err)
	}
	if got != (ScanArgs{URL: "example.com", Render: true}) {
		t.Errorf("arguments %+v", got)
	}
	res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "scan", Arguments: map[string]any{"url": "bad"}})
	if err != nil || !res.IsError || res.Content[0].(*sdk.TextContent).Text != "rejected" {
		t.Errorf("rejection %+v, %v", res, err)
	}
	if res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "scan", Arguments: map[string]any{}}); err == nil && !res.IsError {
		t.Error("a call without url was accepted")
	}
}

// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/collect"
	"github.com/kechol/buhin/internal/evidence"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// withoutTiming drops the fields that differ between two scans of the
// same site.
func withoutTiming(t *testing.T, line string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("%v: %s", err, line)
	}
	delete(m, "scanned_at")
	delete(m, "elapsed_ms")
	return m
}

func TestMCPScanMatchesJSON(t *testing.T) {
	srv := testSite(t)
	rs, err := loadRules()
	if err != nil {
		t.Fatal(err)
	}
	scan, closeScan := mcpScanner(rs, collect.HTTPOptions{Version: version, AllowPrivate: true}, io.Discard)
	defer closeScan()
	got, err := scan(context.Background(), srv.URL+"/", false)
	if err != nil {
		t.Fatal(err)
	}
	_, want, _ := runCLI(t, "", "scan", srv.URL+"/", "--allow-private", "--json")
	g, w := withoutTiming(t, string(got)), withoutTiming(t, want)
	gj, _ := json.Marshal(g)
	wj, _ := json.Marshal(w)
	if string(gj) != string(wj) {
		t.Errorf("MCP result differs from --json:\n%s\n%s", gj, wj)
	}
	if _, err := scan(context.Background(), "http://exa mple.com/", false); err == nil {
		t.Error("an invalid target was scanned")
	}
	// http://x/ is also the relative path http:/x/; a bundle there must
	// not be read.
	b, err := evidence.Read(chatBundle(t))
	if err != nil {
		t.Fatal(err)
	}
	wd := t.TempDir()
	if err := evidence.Write(filepath.Join(wd, "http:", "x"), b); err != nil {
		t.Fatal(err)
	}
	t.Chdir(wd)
	if out, err := scan(context.Background(), "http://x/", false); err == nil && strings.Contains(string(out), "shop.example") {
		t.Errorf("a bundle directory was read: %s", out)
	}
}

// TestMCPServer drives `buhin mcp` over its stdio and checks that a
// private destination is refused.
func TestMCPServer(t *testing.T) {
	srv := testSite(t)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var stderr strings.Builder
	done := make(chan int)
	go func() {
		done <- run([]string{"mcp"}, inR, outW, &stderr)
		outW.Close()
	}()
	ctx := context.Background()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(ctx, &sdk.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "scan", Arguments: map[string]any{"url": srv.URL + "/"}})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*sdk.TextContent).Text
	m := withoutTiming(t, text)
	if m["status"] != "error" || !strings.Contains(text, "private") || len(m["technologies"].([]any)) != 0 {
		t.Errorf("a private destination was scanned: %s", text)
	}
	cs.Close()
	inW.Close()
	if code := <-done; code != exitOK {
		t.Errorf("exit %d: %s", code, stderr.String())
	}
}

// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kechol/buhin/internal/evidence"
)

func needBrowser(t *testing.T) {
	t.Helper()
	if _, ok := BrowserPath(); !ok {
		t.Skip("no Chrome or Chromium installed")
	}
}

func TestRender(t *testing.T) {
	needBrowser(t)
	var internalHits atomic.Int32
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { internalHits.Add(1) }))
	defer internal.Close()
	var gotKey atomic.Value
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<html><head></head><body><div id="app"></div><script>
const s = document.createElement('script'); s.src = '/injected.js'; document.head.appendChild(s);
fetch('/api/data');
fetch(%q).catch(() => {});
document.cookie = 'jsset=abc123; path=/';
document.getElementById('app').innerHTML = '<span class="rendered">hi</span>';
</script></body></html>`, internal.URL+"/secret")
		case "/injected.js":
			w.Header().Set("Content-Type", "text/javascript")
			w.Header().Set("X-Served-By", "edge-7")
			fmt.Fprint(w, "window.injected = 1;")
		case "/api/data":
			gotKey.Store(r.Header.Get("X-Api-Key"))
			fmt.Fprint(w, "{}")
		}
	}))
	defer site.Close()
	internalPort := netip.MustParseAddrPort(strings.TrimPrefix(internal.URL, "http://")).Port()
	f := NewFetcher(HTTPOptions{
		Deny:    func(ap netip.AddrPort) bool { return ap.Port() == internalPort },
		Headers: []string{"X-Api-Key: s3cr3t-value"},
	})
	b := NewBrowser(f, io.Discard)
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := b.Render(ctx, site.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	has := func(in, name, value string) bool {
		return slices.ContainsFunc(r.Evidence, func(e evidence.Evidence) bool {
			return e.In == in && e.Name == name && strings.Contains(e.Value, value) && e.Mode == evidence.Render
		})
	}
	for _, want := range [][3]string{
		{"net.request", "", site.URL + "/injected.js"},
		{"net.request", "", site.URL + "/api/data"},
		{"http.header", "x-served-by", "edge-7"},
		{"http.cookie", "jsset", "abc123"},
	} {
		if !has(want[0], want[1], want[2]) {
			t.Errorf("missing %v in %v", want, r.Evidence)
		}
	}
	if !strings.Contains(r.HTML, `<span class="rendered">hi</span>`) {
		t.Errorf("rendered DOM: %s", r.HTML)
	}
	if internalHits.Load() != 0 || !slices.ContainsFunc(r.Warnings, func(w string) bool { return strings.Contains(w, "refused") }) {
		t.Errorf("denied destination: %d hits, warnings %v", internalHits.Load(), r.Warnings)
	}
	if gotKey.Load() != "s3cr3t-value" {
		t.Errorf("-H on the target origin: %v", gotKey.Load())
	}
}

func TestRenderTimeoutLeavesNoProcess(t *testing.T) {
	needBrowser(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			fmt.Fprint(w, `<html><body><script>setInterval(() => fetch('/poll'), 50)</script></body></html>`)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}))
	defer site.Close()
	b := NewBrowser(NewFetcher(HTTPOptions{Deny: noDeny}), io.Discard)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := b.Render(ctx, site.URL+"/"); err == nil {
		t.Fatal("render of a page that never settles finished")
	}
	pid := b.PID()
	if pid == 0 {
		t.Fatal("browser not started")
	}
	b.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		p, err := os.FindProcess(pid)
		if err != nil || p.Signal(syscall.Signal(0)) != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("browser process %d still running after Close", pid)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

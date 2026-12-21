// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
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
	r, err := b.Render(ctx, site.URL+"/", site.URL+"/", nil, nil)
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
	if _, err := b.Render(ctx, site.URL+"/", site.URL+"/", nil, nil); err == nil {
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

func TestRenderGlobals(t *testing.T) {
	needBrowser(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><script>
window.Acme = {version: '3.2.1', init: function () {}, config: {}};
window.flagged = true;
Object.defineProperty(window, 'trap', {get() { throw new Error('no'); }});
</script></body></html>`)
	}))
	defer site.Close()
	b := NewBrowser(NewFetcher(HTTPOptions{Deny: noDeny}), io.Discard)
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	paths := []string{"Acme.version", "Acme.init", "Acme.config", "flagged", "Missing.deep.path", "trap.x", "Acme.version.length"}
	r, err := b.Render(ctx, site.URL+"/", site.URL+"/", paths, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range r.Evidence {
		if e.In == "js.global" {
			got[e.Path] = e.Value
		}
	}
	want := map[string]string{"Acme.version": "3.2.1", "Acme.init": "", "Acme.config": "", "flagged": "true", "Acme.version.length": "5"}
	if !maps.Equal(got, want) {
		t.Errorf("js.global = %v, want %v (warnings %v)", got, want, r.Warnings)
	}
}

func TestRenderRefusesPermissions(t *testing.T) {
	needBrowser(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><script>
window.perm = {};
for (const n of ['notifications', 'geolocation', 'camera', 'microphone', 'clipboard-read', 'midi']) {
  navigator.permissions.query({name: n}).then(r => { window.perm[n] = r.state; });
}
Notification.requestPermission().then(v => { window.perm.request = v; });
</script></body></html>`)
	}))
	defer site.Close()
	b := NewBrowser(NewFetcher(HTTPOptions{Deny: noDeny}), io.Discard)
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	paths := []string{"perm.notifications", "perm.geolocation", "perm.camera", "perm.microphone", "perm.clipboard-read", "perm.midi", "perm.request"}
	r, err := b.Render(ctx, site.URL+"/", site.URL+"/", paths, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range r.Evidence {
		if e.In == "js.global" {
			got[e.Path] = e.Value
		}
	}
	for _, p := range paths {
		if got[p] != "denied" {
			t.Errorf("%s = %q, want denied (all: %v)", p, got[p], got)
		}
	}
}

func TestBrowserProxyRefusesDeniedDestinations(t *testing.T) {
	var hits atomic.Int32
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer internal.Close()
	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer allowed.Close()
	internalPort := netip.MustParseAddrPort(strings.TrimPrefix(internal.URL, "http://")).Port()
	px, err := startBrowserProxy(NewFetcher(HTTPOptions{Deny: func(ap netip.AddrPort) bool { return ap.Port() == internalPort }}))
	if err != nil {
		t.Fatal(err)
	}
	defer px.Close()
	pu, _ := url.Parse(px.URL())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}
	if r, err := client.Get(allowed.URL); err != nil || r.StatusCode != http.StatusOK {
		t.Fatalf("allowed through the proxy: %v %v", err, r)
	}
	if r, err := client.Get(internal.URL); err == nil && r.StatusCode == http.StatusOK {
		t.Fatalf("denied destination served: %v", r.StatusCode)
	}
	// CONNECT, as used for HTTPS and WebSockets.
	conn, err := net.Dial("tcp", strings.TrimPrefix(px.URL(), "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %[1]s\r\n\r\n", strings.TrimPrefix(internal.URL, "http://"))
	status, _ := bufio.NewReader(conn).ReadString('\n')
	if !strings.Contains(status, "403") {
		t.Fatalf("CONNECT to a denied destination: %q", status)
	}
	if hits.Load() != 0 {
		t.Fatalf("denied destination reached %d times", hits.Load())
	}
}

func TestRenderWorkerRequestsAreChecked(t *testing.T) {
	needBrowser(t)
	var hits atomic.Int32
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		hits.Add(1)
	}))
	defer internal.Close()
	// The worker reports to /done once both denied attempts have settled,
	// so the test knows the worker ran before it counts what got through.
	done := make(chan struct{})
	var once sync.Once
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/done" {
			once.Do(func() { close(done) })
			return
		}
		fmt.Fprintf(w, `<html><body><script>
const src = 'Promise.allSettled([fetch(%q), new Promise(r => { const ws = new WebSocket(%q); ws.onerror = ws.onclose = r; })]).then(() => fetch(location.origin + "/done"));';
new Worker(URL.createObjectURL(new Blob([src], {type: 'text/javascript'})));
</script></body></html>`, internal.URL+"/from-worker", strings.Replace(internal.URL, "http://", "ws://", 1)+"/ws")
	}))
	defer site.Close()
	internalPort := netip.MustParseAddrPort(strings.TrimPrefix(internal.URL, "http://")).Port()
	b := NewBrowser(NewFetcher(HTTPOptions{Deny: func(ap netip.AddrPort) bool { return ap.Port() == internalPort }}), io.Discard)
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := b.Render(ctx, site.URL+"/", site.URL+"/", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("the worker never reported; its requests were not exercised")
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("worker reached a denied destination %d times", n)
	}
}

func TestBrowserProxyUsesTheUserProxy(t *testing.T) {
	var seen []string
	var mu sync.Mutex
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.Host+" "+r.Header.Get("Proxy-Authorization"))
		mu.Unlock()
		if r.Method == http.MethodConnect {
			c, err := net.Dial("tcp", r.Host)
			if err != nil {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusOK)
			client, buf, _ := w.(http.Hijacker).Hijack()
			go io.Copy(c, buf)
			io.Copy(client, c)
			client.Close()
			return
		}
		resp, err := http.DefaultTransport.RoundTrip(r)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	defer upstream.Close()
	var internalHits atomic.Int32
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { internalHits.Add(1) }))
	defer internal.Close()
	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer allowed.Close()
	internalPort := netip.MustParseAddrPort(strings.TrimPrefix(internal.URL, "http://")).Port()
	up, _ := url.Parse(upstream.URL)
	up.User = url.UserPassword("user", "pass")
	px, err := startBrowserProxy(NewFetcher(HTTPOptions{
		Deny:  func(ap netip.AddrPort) bool { return ap.Port() == internalPort },
		Proxy: func(*http.Request) (*url.URL, error) { return up, nil },
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer px.Close()
	pu, _ := url.Parse(px.URL())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}
	if r, err := client.Get(allowed.URL); err != nil || r.StatusCode != http.StatusOK {
		t.Fatalf("plain HTTP through the user proxy: %v %v", err, r)
	}
	tunnel := func(host string) string {
		conn, err := net.Dial("tcp", pu.Host)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %[1]s\r\n\r\n", host)
		br := bufio.NewReader(conn)
		status, _ := br.ReadString('\n')
		if !strings.Contains(status, "200") {
			return status
		}
		br.ReadString('\n')
		fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", host)
		body, _ := io.ReadAll(br)
		return status + string(body)
	}
	allowedHost := strings.TrimPrefix(allowed.URL, "http://")
	if got := tunnel(allowedHost); !strings.HasSuffix(got, "ok") {
		t.Fatalf("tunnel through the user proxy: %q", got)
	}
	if got := tunnel(strings.TrimPrefix(internal.URL, "http://")); !strings.Contains(got, "403") {
		t.Fatalf("tunnel to a denied destination: %q", got)
	}
	if r, err := client.Get(internal.URL); err == nil && r.StatusCode == http.StatusOK {
		t.Fatal("plain HTTP to a denied destination served")
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"GET " + allowedHost + " Basic dXNlcjpwYXNz", "CONNECT " + allowedHost + " Basic dXNlcjpwYXNz"}
	if !slices.Equal(seen, want) {
		t.Fatalf("user proxy saw %q, want %q", seen, want)
	}
	if internalHits.Load() != 0 {
		t.Fatal("denied destination reached")
	}
}

// Headers of third-party responses describe the vendor's servers, not the
// target's (spec §4.4); only the request URL is kept.
func TestRenderKeepsOnlyFirstPartyHeaders(t *testing.T) {
	needBrowser(t)
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Vendor-Edge", "nrt")
		fmt.Fprint(w, `window.vendorLoaded = true`)
	}))
	defer vendor.Close()
	vendorURL := strings.Replace(vendor.URL, "127.0.0.1", "localhost", 1) + "/tag.js"
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Own-Edge", "nrt")
		fmt.Fprintf(w, `<html><body><script src="%s"></script></body></html>`, vendorURL)
	}))
	defer site.Close()
	b := NewBrowser(NewFetcher(HTTPOptions{Deny: noDeny}), io.Discard)
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := b.Render(ctx, site.URL+"/", site.URL+"/", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var requested, own, vendorHeader bool
	for _, e := range r.Evidence {
		switch {
		case e.In == "net.request" && e.Value == vendorURL:
			requested = true
		case e.In == "http.header" && e.Name == "x-own-edge":
			own = true
		case e.In == "http.header" && e.Name == "x-vendor-edge":
			vendorHeader = true
		}
	}
	if !requested || !own || vendorHeader {
		t.Fatalf("vendor requested %v, own header %v, vendor header %v (warnings %v)", requested, own, vendorHeader, r.Warnings)
	}
}

func TestRenderFrameDOM(t *testing.T) {
	needBrowser(t)
	widget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><script>document.body.innerHTML += '<div id="chat-widget"></div>'</script></body></html>`)
	}))
	defer widget.Close()
	// localhost and 127.0.0.1 are different registrable domains, and
	// different sites, so the widget runs in its own process.
	widgetURL := strings.Replace(widget.URL, "127.0.0.1", "localhost", 1) + "/"
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/own" {
			fmt.Fprint(w, `<html><body><script>document.body.innerHTML += '<div id="own-panel"></div>'</script></body></html>`)
			return
		}
		fmt.Fprintf(w, `<html><body><iframe src="/own"></iframe><iframe src="%s"></iframe></body></html>`, widgetURL)
	}))
	defer site.Close()
	b := NewBrowser(NewFetcher(HTTPOptions{Deny: noDeny}), io.Discard)
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := b.Render(ctx, site.URL+"/", site.URL+"/", nil, [][2]string{{"#chat-widget", ""}, {"#own-panel", ""}})
	if err != nil {
		t.Fatal(err)
	}
	scopes := map[string]evidence.Scope{}
	for _, e := range r.Evidence {
		if e.In == "html.dom" && e.Mode == evidence.Render {
			scopes[e.Select] = e.Scope
		}
	}
	want := map[string]evidence.Scope{"#chat-widget": evidence.ThirdParty, "#own-panel": evidence.FirstParty}
	if !maps.Equal(scopes, want) {
		t.Fatalf("frame html.dom scopes = %v, want %v (warnings %v)", scopes, want, r.Warnings)
	}
}

// A frame that Chrome runs in a process of its own is skipped with a warning,
// and the page is still read (spec §4.4).
func TestRenderOutOfProcessFrame(t *testing.T) {
	needBrowser(t)
	widget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><div id="chat-widget"></div></body></html>`)
	}))
	defer widget.Close()
	widgetURL := strings.Replace(widget.URL, "127.0.0.1", "localhost", 1) + "/"
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><body><div id="own-panel"></div><iframe src="%s"></iframe></body></html>`, widgetURL)
	}))
	defer site.Close()
	b := NewBrowser(NewFetcher(HTTPOptions{Deny: noDeny}), io.Discard)
	// Every cross-site frame then runs in its own process.
	b.launchFlags = map[string]string{"site-per-process": ""}
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := b.Render(ctx, site.URL+"/", site.URL+"/", nil, [][2]string{{"#chat-widget", ""}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(r.Warnings, func(w string) bool { return strings.Contains(w, widgetURL) && strings.Contains(w, "another process") }) {
		t.Fatalf("no warning about the out-of-process frame: %v", r.Warnings)
	}
}

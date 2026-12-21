// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kechol/buhin/internal/evidence"
)

func port(t *testing.T, s *httptest.Server) uint16 {
	t.Helper()
	u, _ := url.Parse(s.URL)
	p, _ := strconv.Atoi(u.Port())
	return uint16(p)
}

// denyPort refuses one port only, standing in for "this destination is
// private" in tests that must run on loopback.
func denyPort(p uint16) func(netip.AddrPort) bool {
	return func(a netip.AddrPort) bool { return a.Port() == p }
}

func TestRedirectToRefusedDestination(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("secret")) }))
	defer internal.Close()
	public := httptest.NewServer(http.RedirectHandler(internal.URL, http.StatusFound))
	defer public.Close()
	f := NewFetcher(HTTPOptions{Deny: denyPort(port(t, internal))})
	if _, err := f.Get(context.Background(), public.URL); !errors.Is(err, ErrRefused) {
		t.Fatalf("redirect to refused destination: err = %v", err)
	}
	if _, err := f.Get(context.Background(), internal.URL); !errors.Is(err, ErrRefused) {
		t.Fatalf("direct request to refused destination: err = %v", err)
	}
	allowed := NewFetcher(HTTPOptions{Deny: denyPort(port(t, internal)), AllowPrivate: true})
	if r, err := allowed.Get(context.Background(), public.URL); err != nil || string(r.Body) != "secret" {
		t.Fatalf("--allow-private: %v %v", r, err)
	}
	for addr, want := range map[string]bool{
		"127.0.0.1:80": true, "[fe80::1]:80": true, "10.1.2.3:80": true, "100.64.0.1:80": true,
		"198.18.0.1:80": true, "0.1.2.3:80": true, "[64:ff9b::a00:1]:80": true, "[2002:7f00:1::]:80": true,
		"[::ffff:192.168.0.1]:80": true, "[ff02::1]:80": true, "[2001:0:4136:e378:8000:63bf:3fff:fdd2]:80": true,
		"[64:ff9b:1::a00:1]:80": true, "[::7f00:1]:80": true, "[fd00::1]:80": true,
		"93.184.216.34:443": false, "[2606:4700::1111]:443": false, "[64:ff9b::5db8:d822]:443": false,
	} {
		if got := DenyPrivate(netip.MustParseAddrPort(addr)); got != want {
			t.Errorf("DenyPrivate(%s) = %v, want %v", addr, got, want)
		}
	}
}

func noDeny(netip.AddrPort) bool { return false }

func TestLimitsWarn(t *testing.T) {
	big := strings.Repeat("a", 2000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			w.Write([]byte(big))
		case "/bomb":
			var buf bytes.Buffer
			zw := gzip.NewWriter(&buf)
			zw.Write([]byte(big))
			zw.Close()
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(buf.Bytes())
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		}
	}))
	defer srv.Close()
	f := NewFetcher(HTTPOptions{Deny: noDeny, MaxResponseBytes: 1000, MaxDecompressedBytes: 1500, MaxRedirects: 3, RequestsPerSecond: 1000})
	ctx := context.Background()
	r, err := f.Get(ctx, srv.URL+"/big")
	if err != nil || len(r.Body) != 1000 || !strings.Contains(strings.Join(r.Warnings, ""), "truncated at 1000") {
		t.Fatalf("size limit: %v %d %v", err, len(r.Body), r.Warnings)
	}
	r, err = f.Get(ctx, srv.URL+"/bomb")
	if err != nil || len(r.Body) != 1500 || !strings.Contains(strings.Join(r.Warnings, ""), "decompressed body truncated") {
		t.Fatalf("decompressed limit: %v %d %v", err, len(r.Body), r.Warnings)
	}
	r, err = f.Get(ctx, srv.URL+"/loop")
	if err != nil || r.StatusCode != http.StatusFound || !strings.Contains(strings.Join(r.Warnings, ""), "stopped after 3 redirects") {
		t.Fatalf("redirect limit: %v %v", err, r)
	}
}

func TestRateLimitPerHost(t *testing.T) {
	var mu sync.Mutex
	var times []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		times = append(times, time.Now())
		mu.Unlock()
	}))
	defer srv.Close()
	f := NewFetcher(HTTPOptions{Deny: noDeny, RequestsPerSecond: 10})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.Get(context.Background(), srv.URL); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(times) != 4 {
		t.Fatalf("%d requests", len(times))
	}
	if spread := times[3].Sub(times[0]); spread < 250*time.Millisecond {
		t.Fatalf("4 requests at 10/s spread over %v, want >= 300ms", spread)
	}
}

func TestHeadersCookiesAndUserAgent(t *testing.T) {
	var gotUA, gotCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "first", Value: "1"})
			http.Redirect(w, r, "/home", http.StatusFound)
			return
		}
		gotUA, gotCookie = r.UserAgent(), r.Header.Get("Cookie")
		w.Header().Set("X-Powered-By", "Next.js 14.2.5")
		http.SetCookie(w, &http.Cookie{Name: "second", Value: "2"})
	}))
	defer srv.Close()
	f := NewFetcher(HTTPOptions{Deny: noDeny, Version: "1.0", Headers: []string{"Cookie: consent=yes"}, RequestsPerSecond: 1000})
	r, err := f.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if gotUA != UserAgent("1.0") || !strings.Contains(gotCookie, "consent=yes") {
		t.Fatalf("UA %q cookie %q", gotUA, gotCookie)
	}
	ev := HTTPEvidence(r, evidence.FirstParty)
	var got []string
	for _, e := range ev {
		if e.In != "http.header" {
			got = append(got, e.In+":"+e.Name+"="+e.Value)
		}
	}
	want := "http.cookie:first=1,http.cookie:second=2,page.url:=" + srv.URL + "/home"
	if strings.Join(got, ",") != want {
		t.Fatalf("got %v, want %s", got, want)
	}
	found := false
	for _, e := range ev {
		found = found || e.In == "http.header" && e.Name == "x-powered-by" && e.Value == "Next.js 14.2.5"
	}
	if !found {
		t.Fatal("x-powered-by header evidence missing")
	}
}

func TestInsecure(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	if _, err := NewFetcher(HTTPOptions{Deny: noDeny}).Get(context.Background(), srv.URL); err == nil {
		t.Fatal("self-signed certificate accepted without --insecure")
	}
	r, err := NewFetcher(HTTPOptions{Deny: noDeny, Insecure: true}).Get(context.Background(), srv.URL)
	if err != nil || !strings.Contains(strings.Join(r.Warnings, ""), "not verified") {
		t.Fatalf("--insecure: %v %v", err, r)
	}
}

// Most sites negotiate HTTP/2 over TLS; the fetcher must speak it when the
// server picks it.
func TestHTTP2Server(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.Proto)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	r, err := NewFetcher(HTTPOptions{Deny: noDeny, Insecure: true}).Get(context.Background(), srv.URL)
	if err != nil || string(r.Body) != "HTTP/2.0" {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestUserHeadersStayOnTheTargetHost(t *testing.T) {
	var leaked string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = r.Header.Get("X-Api-Key")
	}))
	defer other.Close()
	// 127.0.0.1 and localhost are different hosts for the redirect check.
	target := httptest.NewServer(http.RedirectHandler(strings.Replace(other.URL, "127.0.0.1", "localhost", 1), http.StatusFound))
	defer target.Close()
	f := NewFetcher(HTTPOptions{Deny: noDeny, Headers: []string{"X-Api-Key: s3cr3t"}, RequestsPerSecond: 1000})
	if _, err := f.Get(context.Background(), target.URL); err != nil {
		t.Fatal(err)
	}
	if leaked != "" {
		t.Fatalf("X-Api-Key sent to another host: %q", leaked)
	}
}

type countingResolver struct{ n atomic.Int32 }

func (c *countingResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	c.n.Add(1)
	return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
}

func TestFetcherResolvesOncePerConnection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	res := &countingResolver{}
	f := NewFetcher(HTTPOptions{Deny: noDeny, Resolver: res, RequestsPerSecond: 1000})
	for range 5 {
		if _, err := f.Get(context.Background(), "http://site.example:"+port+"/"); err != nil {
			t.Fatal(err)
		}
	}
	if n := res.n.Load(); n != 1 {
		t.Errorf("%d lookups for 5 requests on one connection", n)
	}
}

func TestFetcherUserAgentEverywhere(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.Header }))
	defer srv.Close()
	f := NewFetcher(HTTPOptions{Deny: noDeny, Headers: []string{"User-Agent: custom", "Cookie: s=1"}})
	if _, err := f.GetFor(context.Background(), srv.URL+"/a.js", "https://www.example.com/"); err != nil {
		t.Fatal(err)
	}
	if got.Get("User-Agent") != "custom" || got.Get("Cookie") != "" {
		t.Errorf("third-party request headers: %v", got)
	}
}

func TestUserHeadersNotSentViaThirdPartyRedirect(t *testing.T) {
	var got []string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+"="+r.Header.Get("X-Api-Key"))
	}))
	defer target.Close()
	// A third-party asset (on localhost) redirecting to the target origin.
	third := httptest.NewServer(http.RedirectHandler(target.URL+"/admin", http.StatusFound))
	defer third.Close()
	f := NewFetcher(HTTPOptions{Deny: noDeny, Headers: []string{"X-Api-Key: s3cr3t"}, RequestsPerSecond: 1000})
	asset := strings.Replace(third.URL, "127.0.0.1", "localhost", 1) + "/a.js"
	if _, err := f.GetFor(context.Background(), asset, target.URL+"/"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.GetFor(context.Background(), target.URL+"/b.js", target.URL+"/"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/admin=", "/b.js=s3cr3t"}; !slices.Equal(got, want) {
		t.Fatalf("requests on the target: %v, want %v", got, want)
	}
}

func TestUserHeadersNotSentAfterLeavingTheTarget(t *testing.T) {
	var got []string
	var target *httptest.Server
	target = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+"="+r.Header.Get("X-Api-Key"))
		if r.URL.Path == "/" {
			// To another origin, which sends the client back.
			http.Redirect(w, r, strings.Replace(target.URL, "127.0.0.1", "localhost", 1)+"/away", http.StatusFound)
		}
	}))
	defer target.Close()
	f := NewFetcher(HTTPOptions{Deny: noDeny, Headers: []string{"X-Api-Key: s3cr3t"}, RequestsPerSecond: 1000})
	// localhost:port/away is another origin; make it redirect back.
	f.client.Transport = redirectBack{f.client.Transport, target.URL + "/admin"}
	if _, err := f.Get(context.Background(), target.URL+"/"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/=s3cr3t", "/admin="}; !slices.Equal(got, want) {
		t.Fatalf("requests on the target: %v, want %v", got, want)
	}
}

// redirectBack answers every request to localhost with a redirect to to.
type redirectBack struct {
	http.RoundTripper
	to string
}

func (b redirectBack) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() == "localhost" {
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {b.to}}, Body: http.NoBody, Request: r}, nil
	}
	return b.RoundTripper.RoundTrip(r)
}

type fixedResolver string

func (r fixedResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr(string(r))}, nil
}

func TestFetcherThroughPrivateProxy(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "via proxy "+r.URL.Host)
	}))
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	viaProxy := func(*http.Request) (*url.URL, error) { return pu, nil }
	// The proxy is on loopback; the destination resolves to a public address.
	f := NewFetcher(HTTPOptions{Proxy: viaProxy, Resolver: fixedResolver("93.184.215.14"), RequestsPerSecond: 1000})
	r, err := f.Get(context.Background(), "http://site.example/")
	if err != nil || string(r.Body) != "via proxy site.example" {
		t.Fatalf("through a loopback proxy: %v %v", err, r)
	}
	// The proxy's own address reached directly (no proxy for that request)
	// is still checked, though the dialler lets proxy addresses through.
	direct := func(r *http.Request) (*url.URL, error) {
		if r.URL.Host == "site.example" {
			return pu, nil
		}
		return nil, nil
	}
	f = NewFetcher(HTTPOptions{Proxy: direct, Resolver: fixedResolver("93.184.215.14"), RequestsPerSecond: 1000})
	if _, err := f.Get(context.Background(), "http://site.example/"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Get(context.Background(), proxy.URL+"/"); !errors.Is(err, ErrRefused) {
		t.Fatalf("proxy address reached directly: %v", err)
	}
	// A private destination is still refused before reaching the proxy.
	f = NewFetcher(HTTPOptions{Proxy: viaProxy, Resolver: fixedResolver("10.0.0.1"), RequestsPerSecond: 1000})
	if _, err := f.Get(context.Background(), "http://internal.example/"); !errors.Is(err, ErrRefused) {
		t.Fatalf("private destination through a proxy: %v", err)
	}
}

func TestDecodeZlibDeflate(t *testing.T) {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	zw.Write([]byte("<html>zlib</html>"))
	zw.Close()
	f := NewFetcher(HTTPOptions{})
	if got, err := f.decode("deflate", buf.Bytes()); err != nil || string(got) != "<html>zlib</html>" {
		t.Fatalf("zlib deflate: %q %v", got, err)
	}
}

func TestDocumentationRangesDenied(t *testing.T) {
	for _, a := range []string{"192.0.2.1", "198.51.100.7", "203.0.113.7", "192.88.99.1", "2001:db8::7"} {
		if !DenyPrivate(netip.AddrPortFrom(netip.MustParseAddr(a), 443)) {
			t.Errorf("%s allowed", a)
		}
	}
}

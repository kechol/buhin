// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/evidence"
	"golang.org/x/net/publicsuffix"
)

// RepositoryURL appears in the default User-Agent (spec §4.2).
const RepositoryURL = "https://github.com/kechol/buhin"

// UserAgent is the default User-Agent for a buhin version.
func UserAgent(version string) string {
	return fmt.Sprintf("buhin/%s (+%s)", version, RepositoryURL)
}

// ErrRefused is returned when a destination is a private, loopback or
// link-local address and --allow-private is not set.
var ErrRefused = errors.New("destination refused")

// specialUse are non-public ranges beyond what netip classifies: "this
// network", carrier-grade NAT, IETF protocol assignments, documentation,
// the 6to4 relay anycast, benchmarking, reserved, and IPv6 documentation.
var specialUse = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// DenyPrivate reports whether an address is private, loopback, link-local,
// multicast, unspecified or another non-public range (spec §4.2). IPv6 is
// allowed only within global unicast (2000::/3), minus the IETF protocol
// assignments (including Teredo) and 6to4, whose embedded IPv4 addresses
// could point anywhere. The well-known NAT64 prefix is judged by its
// embedded IPv4 address so that DNS64 networks can still scan IPv4 sites.
func DenyPrivate(a netip.AddrPort) bool {
	ip := a.Addr().Unmap()
	if ip.Is6() {
		if nat64.Contains(ip) {
			b := ip.As16()
			return denied(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
		}
		if !globalUnicast.Contains(ip) || ietf.Contains(ip) || sixToFour.Contains(ip) {
			return true
		}
	}
	return denied(ip)
}

func denied(ip netip.Addr) bool {
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, p := range specialUse {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

var (
	nat64         = netip.MustParsePrefix("64:ff9b::/96")
	globalUnicast = netip.MustParsePrefix("2000::/3")
	ietf          = netip.MustParsePrefix("2001::/23")
	sixToFour     = netip.MustParsePrefix("2002::/16")
)

// HostResolver resolves host names to addresses; *net.Resolver is one.
type HostResolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// HTTPOptions configures a Fetcher. Zero limits use the initial values of
// spec §4.2.
type HTTPOptions struct {
	Version      string
	Headers      []string
	Insecure     bool
	AllowPrivate bool
	// Deny decides which destinations are refused; tests replace it.
	Deny func(netip.AddrPort) bool
	// Resolver resolves host names; nil means net.DefaultResolver.
	Resolver HostResolver
	// Proxy chooses the proxy of a request; nil means the environment
	// (HTTPS_PROXY, HTTP_PROXY, NO_PROXY).
	Proxy func(*http.Request) (*url.URL, error)

	MaxResponseBytes     int64
	MaxDecompressedBytes int64
	MaxRedirects         int
	MaxConnsPerHost      int
	RequestsPerSecond    float64
}

func (o *HTTPOptions) defaults() {
	if o.Deny == nil {
		o.Deny = DenyPrivate
	}
	if o.Resolver == nil {
		o.Resolver = net.DefaultResolver
	}
	if o.Proxy == nil {
		o.Proxy = http.ProxyFromEnvironment
	}
	if o.MaxResponseBytes == 0 {
		o.MaxResponseBytes = config.MaxResponseBytes
	}
	if o.MaxDecompressedBytes == 0 {
		o.MaxDecompressedBytes = config.MaxDecompressedBytes
	}
	if o.MaxRedirects == 0 {
		o.MaxRedirects = config.MaxRedirects
	}
	if o.MaxConnsPerHost == 0 {
		o.MaxConnsPerHost = config.MaxConnsPerHost
	}
	if o.RequestsPerSecond == 0 {
		o.RequestsPerSecond = config.RequestsPerSecondPerHost
	}
}

// Fetcher performs the GET requests of one scan run. It is safe for
// concurrent use; the per-host limits apply across all targets of the run.
type Fetcher struct {
	o       HTTPOptions
	headers [][2]string // -H as name, value
	client  *http.Client
	proxy   func(*http.Request) (*url.URL, error)
	hosts   sync.Map // host -> *hostLimit
	// robotsTxt holds each origin's *robotsEntry.
	robotsTxt sync.Map
}

type hostLimit struct {
	sem  chan struct{}
	mu   sync.Mutex
	next time.Time
}

// Response is a fetched URL.
type Response struct {
	URL        string
	StatusCode int
	Header     http.Header
	Body       []byte
	// SetCookies holds every Set-Cookie seen along the redirect chain.
	SetCookies []string
	// TLS is the state of the connection that served the final response.
	TLS      *tls.ConnectionState
	Warnings []string
}

// NewFetcher creates a Fetcher.
func NewFetcher(o HTTPOptions) *Fetcher {
	o.defaults()
	f := &Fetcher{o: o}
	for _, h := range o.Headers {
		name, value, _ := strings.Cut(h, ":")
		f.headers = append(f.headers, [2]string{strings.TrimSpace(name), strings.TrimSpace(value)})
	}
	// HTTP/2 must be enabled explicitly with a custom DialContext. Without
	// it, the clones below still offer h2 in TLS and then read the server's
	// HTTP/2 frames as an HTTP/1.1 response.
	base := http.Transport{
		ForceAttemptHTTP2:   true,
		DisableCompression:  true,
		MaxConnsPerHost:     o.MaxConnsPerHost,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	if o.Insecure {
		base.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	// Direct requests refuse denied destinations when dialling.
	direct := base.Clone()
	direct.DialContext = f.dial
	// Proxied requests dial only the proxy, infrastructure the user chose
	// and usually on a private address; the destination behind it is
	// checked in checkURL.
	proxied := base.Clone()
	proxied.Proxy = func(req *http.Request) (*url.URL, error) {
		p, err := o.Proxy(req)
		if err == nil && p == nil {
			err = errors.New("no proxy for a proxied request")
		}
		return p, err
	}
	proxied.DialContext = dialer.DialContext
	jar, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	f.proxy = o.Proxy
	f.client = &http.Client{Transport: limited{f, direct, proxied}, Jar: jar}
	return f
}

// verifyChain verifies what --insecure skipped, so that the problem can be
// reported as a warning.
func verifyChain(cs *tls.ConnectionState, host string) error {
	if len(cs.PeerCertificates) == 0 {
		return errors.New("no certificate")
	}
	opts := x509.VerifyOptions{DNSName: host, Intermediates: x509.NewCertPool()}
	for _, c := range cs.PeerCertificates[1:] {
		opts.Intermediates.AddCert(c)
	}
	_, err := cs.PeerCertificates[0].Verify(opts)
	return err
}

// resolve returns the allowed addresses of host:port, refusing denied ones
// unless private destinations are allowed.
func (f *Fetcher) resolve(ctx context.Context, hostport string) ([]netip.AddrPort, error) {
	host, portStr, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, err
	}
	var addrs []netip.Addr
	if a, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{a}
	} else {
		ips, err := f.o.Resolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		addrs = ips
	}
	var allowed []netip.AddrPort
	for _, a := range addrs {
		ap := netip.AddrPortFrom(a.Unmap(), uint16(port))
		if f.o.AllowPrivate || !f.o.Deny(ap) {
			allowed = append(allowed, ap)
		}
	}
	if len(allowed) > 0 {
		return allowed, nil
	}
	return nil, fmt.Errorf("%w: %s resolves only to private, loopback or link-local addresses (use --allow-private)", ErrRefused, host)
}

// checkURL refuses non-HTTP schemes. Direct requests have their
// destination refused when dialled; a proxied request dials the proxy, so
// its destination is resolved and checked here.
func (f *Fetcher) checkURL(req *http.Request) error {
	u := req.URL
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: scheme %q", ErrRefused, u.Scheme)
	}
	if p, err := f.proxy(req); err != nil || p == nil {
		return err
	}
	_, err := f.resolve(req.Context(), hostPort(u))
	return err
}

var dialer = &net.Dialer{Timeout: 10 * time.Second}

// dial connects to host:port at an address the destination rule allows,
// resolving the name itself so that the address checked is the one used.
func (f *Fetcher) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	allowed, err := f.resolve(ctx, addr)
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, ap := range allowed {
		c, err := dialer.DialContext(ctx, network, ap.String())
		if err == nil {
			return c, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

// connect opens a TCP connection to hostPort for TLS, as an HTTPS request
// would reach it: through the user's proxy, with a tunnel, when one applies
// and the destination passes checkURL, else with dial.
func (f *Fetcher) connect(ctx context.Context, hostPort string) (net.Conn, error) {
	req := (&http.Request{URL: &url.URL{Scheme: "https", Host: hostPort}, Header: http.Header{}}).WithContext(ctx)
	up, err := f.proxy(req)
	if err != nil {
		return nil, err
	}
	if up == nil {
		return f.dial(ctx, "tcp", hostPort)
	}
	if err := f.checkURL(req); err != nil {
		return nil, err
	}
	return tunnelVia(ctx, up, hostPort, f.o.Insecure)
}

// allowed refuses what a request to u may not reach: schemes other than
// HTTP(S) and WebSocket, and denied destinations (resolved here, so the
// answer can change before another client connects; spec §10).
func (f *Fetcher) allowed(ctx context.Context, u *url.URL) error {
	switch u.Scheme {
	case "http", "https", "ws", "wss":
	default:
		return fmt.Errorf("%w: scheme %q", ErrRefused, u.Scheme)
	}
	_, err := f.resolve(ctx, hostPort(u))
	return err
}

// userAgent is the User-Agent requests carry: a -H value, else the default.
func (f *Fetcher) userAgent() string {
	for _, h := range f.headers {
		if strings.EqualFold(h[0], "User-Agent") {
			return h[1]
		}
	}
	return UserAgent(f.o.Version)
}

// hostPort is the host:port a URL connects to.
func hostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "ws": "80", "https": "443", "wss": "443"}[u.Scheme]
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// limited sends each request, redirect hops included, through the direct
// or the proxied transport, applying the per-host limits (wait) and holding
// the connection slot until the body is closed.
type limited struct {
	f       *Fetcher
	direct  http.RoundTripper
	proxied http.RoundTripper
}

func (l limited) RoundTrip(req *http.Request) (*http.Response, error) {
	next := l.direct
	if p, err := l.f.proxy(req); err != nil {
		return nil, err
	} else if p != nil {
		next = l.proxied
	}
	release, err := l.f.wait(req.Context(), req.URL.Hostname())
	if err != nil {
		return nil, err
	}
	resp, err := next.RoundTrip(req)
	if err != nil {
		release()
		return nil, err
	}
	resp.Body = &releaseOnClose{ReadCloser: resp.Body, release: sync.OnceFunc(release)}
	return resp, nil
}

type releaseOnClose struct {
	io.ReadCloser
	release func()
}

func (r *releaseOnClose) Close() error {
	defer r.release()
	return r.ReadCloser.Close()
}

func sameOrigin(a, b *url.URL) bool { return a.Scheme == b.Scheme && a.Host == b.Host }

// setHeaders applies the -H values to a request: User-Agent always, the
// others only when it and every earlier request of its redirect chain are
// on the target's origin. They may be credentials meant for the target
// alone, so they never go over a downgraded connection, and no other
// origin can redirect to the target to have them sent.
func (f *Fetcher) setHeaders(req *http.Request, target *url.URL, via []*http.Request) {
	same := sameOrigin(req.URL, target)
	for _, v := range via {
		same = same && sameOrigin(v.URL, target)
	}
	for _, h := range f.headers {
		switch {
		case strings.EqualFold(h[0], "User-Agent"), same:
			req.Header.Set(h[0], h[1])
		default:
			req.Header.Del(h[0])
		}
	}
}

// wait applies the per-host concurrency and rate limits to host, a host
// name without a port; release must be called when the request is done.
func (f *Fetcher) wait(ctx context.Context, host string) (release func(), err error) {
	v, _ := f.hosts.LoadOrStore(host, &hostLimit{sem: make(chan struct{}, f.o.MaxConnsPerHost)})
	h := v.(*hostLimit)
	select {
	case h.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	h.mu.Lock()
	now := time.Now()
	at := h.next
	if at.Before(now) {
		at = now
	}
	h.next = at.Add(time.Duration(float64(time.Second) / f.o.RequestsPerSecond))
	h.mu.Unlock()
	if d := time.Until(at); d > 0 {
		t := time.NewTimer(d)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			<-h.sem
			return nil, ctx.Err()
		}
	}
	return func() { <-h.sem }, nil
}

// Get fetches the target URL rawURL, following up to MaxRedirects
// redirects.
func (f *Fetcher) Get(ctx context.Context, rawURL string) (*Response, error) {
	return f.GetFor(ctx, rawURL, rawURL)
}

// GetFor fetches a URL of the scan of targetURL, such as one its page
// references; -H values go to targetURL's origin only (setHeaders).
func (f *Fetcher) GetFor(ctx context.Context, rawURL, targetURL string) (*Response, error) {
	target, err := url.Parse(targetURL)
	if err != nil {
		return nil, err
	}
	resp := &Response{}
	client := *f.client
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		f.setHeaders(req, target, via)
		if req.Response != nil {
			resp.SetCookies = append(resp.SetCookies, req.Response.Header.Values("Set-Cookie")...)
		}
		if len(via) > f.o.MaxRedirects {
			resp.Warnings = append(resp.Warnings, fmt.Sprintf("stopped after %d redirects at %s", f.o.MaxRedirects, req.URL))
			return http.ErrUseLastResponse
		}
		return f.checkURL(req)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if err := f.checkURL(req); err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent(f.o.Version))
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	f.setHeaders(req, target, nil)
	r, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	resp.URL = r.Request.URL.String()
	resp.StatusCode = r.StatusCode
	resp.Header = r.Header
	resp.TLS = r.TLS
	resp.SetCookies = append(resp.SetCookies, r.Header.Values("Set-Cookie")...)
	raw, err := io.ReadAll(io.LimitReader(r.Body, f.o.MaxResponseBytes+1))
	if err != nil {
		if len(raw) == 0 {
			return nil, err
		}
		resp.Warnings = append(resp.Warnings, fmt.Sprintf("response of %s cut short after %d bytes: %v", resp.URL, len(raw), err))
	}
	if int64(len(raw)) > f.o.MaxResponseBytes {
		raw = raw[:f.o.MaxResponseBytes]
		resp.Warnings = append(resp.Warnings, fmt.Sprintf("response of %s truncated at %d bytes", resp.URL, f.o.MaxResponseBytes))
	}
	resp.Body, err = f.decode(r.Header.Get("Content-Encoding"), raw)
	if err != nil {
		resp.Warnings = append(resp.Warnings, fmt.Sprintf("%s: %v", resp.URL, err))
	}
	if f.o.Insecure && r.TLS != nil {
		host := r.Request.URL.Hostname()
		if err := verifyChain(r.TLS, host); err != nil {
			resp.Warnings = append(resp.Warnings, fmt.Sprintf("TLS certificate of %s not verified (--insecure): %v", host, err))
		}
	}
	return resp, nil
}

// decode undoes gzip or deflate, stopping at MaxDecompressedBytes.
func (f *Fetcher) decode(encoding string, raw []byte) ([]byte, error) {
	var r io.Reader
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "", "identity":
		return raw, nil
	case "gzip", "x-gzip":
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return raw, fmt.Errorf("gzip: %w", err)
		}
		r = zr
	case "deflate":
		// HTTP deflate is zlib (RFC 9110); some servers send raw DEFLATE.
		if zr, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
			r = zr
		} else {
			r = flate.NewReader(bytes.NewReader(raw))
		}
	default:
		return raw, fmt.Errorf("unsupported content encoding %q", encoding)
	}
	out, err := io.ReadAll(io.LimitReader(r, f.o.MaxDecompressedBytes+1))
	if int64(len(out)) > f.o.MaxDecompressedBytes {
		return out[:f.o.MaxDecompressedBytes], fmt.Errorf("decompressed body truncated at %d bytes", f.o.MaxDecompressedBytes)
	}
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return out, err
	}
	return out, nil
}

// HTTPEvidence turns the response of the target page into http.header,
// http.cookie and page.url evidence.
func HTTPEvidence(resp *Response, scope evidence.Scope) []evidence.Evidence {
	h := resp.Header.Clone()
	h.Del("Set-Cookie")
	out := headerEvidence("http.header", h, "", resp.URL, scope, evidence.Passive)
	add := func(in, name, value string) {
		out = append(out, evidence.Evidence{In: in, Name: name, Value: value, URL: resp.URL, Scope: scope, Mode: evidence.Passive})
	}
	for _, c := range resp.SetCookies {
		if parsed, err := http.ParseSetCookie(c); err == nil {
			add("http.cookie", parsed.Name, parsed.Value)
		}
	}
	add("page.url", "", resp.URL)
	return out
}

// headerEvidence turns header fields into evidence of the selector in, one
// record per value, with lowercase names in name order.
func headerEvidence(in string, h http.Header, path, rawURL string, scope evidence.Scope, mode evidence.Mode) []evidence.Evidence {
	names := slices.Sorted(maps.Keys(h))
	var out []evidence.Evidence
	for _, name := range names {
		for _, v := range h[name] {
			out = append(out, evidence.Evidence{In: in, Name: strings.ToLower(name), Path: path, Value: v, URL: rawURL, Scope: scope, Mode: mode})
		}
	}
	return out
}

// robotsAnswer is what an origin answered for /robots.txt.
type robotsAnswer struct {
	body   string
	status int
	err    error
}

// robotsEntry caches one origin's robotsAnswer.
type robotsEntry struct {
	mu     sync.Mutex
	done   bool
	answer robotsAnswer
}

// robots fetches origin's /robots.txt once per run, for the assets step
// and active probes alike. A fetch cut short by the caller's context is
// not kept, since that context belongs to one target.
func (f *Fetcher) robots(ctx context.Context, origin, targetURL string) robotsAnswer {
	v, _ := f.robotsTxt.LoadOrStore(origin, &robotsEntry{})
	e := v.(*robotsEntry)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.done {
		return e.answer
	}
	var a robotsAnswer
	if r, err := f.GetFor(ctx, origin+"/robots.txt", targetURL); err != nil {
		a.err = err
	} else {
		a.body, a.status = string(r.Body), r.StatusCode
	}
	if ctx.Err() == nil {
		e.done, e.answer = true, a
	}
	return a
}

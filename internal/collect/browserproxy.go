// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// browserProxy is the HTTP proxy the browser sends all its traffic through
// (spec §4.4). Every connection the browser makes, from any frame, worker
// or WebSocket, goes to an address the destination rule allows: directly
// with Fetcher.dial, which resolves names itself, or, when the user's proxy
// settings name a proxy for the destination, through that proxy after the
// destination is checked, as the HTTP client does.
type browserProxy struct {
	f        *Fetcher
	ln       net.Listener
	srv      *http.Server
	direct   *http.Transport
	upstream *http.Transport
}

func startBrowserProxy(f *Fetcher) (*browserProxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	base := &http.Transport{
		DisableCompression:  true,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	p := &browserProxy{f: f, ln: ln, direct: base.Clone(), upstream: base.Clone()}
	p.direct.DialContext = f.dial
	p.upstream.Proxy = f.proxy
	p.upstream.DialContext = dialer.DialContext
	p.srv = &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go p.srv.Serve(ln)
	return p, nil
}

// URL is the proxy address for the browser's --proxy-server.
func (p *browserProxy) URL() string { return "http://" + p.ln.Addr().String() }

func (p *browserProxy) Close() {
	p.srv.Close()
	p.direct.CloseIdleConnections()
	p.upstream.CloseIdleConnections()
}

// hopHeaders are removed when forwarding plain HTTP requests.
var hopHeaders = []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade"}

func (p *browserProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.tunnel(w, r)
		return
	}
	if r.URL.Scheme != "http" || r.URL.Host == "" {
		http.Error(w, "buhin: not a proxy request", http.StatusBadRequest)
		return
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	for _, h := range hopHeaders {
		out.Header.Del(h)
	}
	tr := p.direct
	up, err := p.f.proxy(out)
	if err == nil && up != nil {
		tr = p.upstream
		err = p.f.checkURL(out)
	}
	var resp *http.Response
	if err == nil {
		resp, err = tr.RoundTrip(out)
	}
	if err != nil {
		http.Error(w, "buhin: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for _, h := range hopHeaders {
		resp.Header.Del(h)
	}
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

// tunnel serves CONNECT, used for HTTPS and WebSockets.
func (p *browserProxy) tunnel(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	upstream, err := p.connect(ctx, r.Host)
	cancel()
	if err != nil {
		http.Error(w, "buhin: "+err.Error(), http.StatusForbidden)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		upstream.Close()
		http.Error(w, "buhin: hijacking not supported", http.StatusInternalServerError)
		return
	}
	client, buf, err := hj.Hijack()
	if err != nil {
		upstream.Close()
		return
	}
	if _, err := client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		client.Close()
		upstream.Close()
		return
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		if buf.Reader.Buffered() > 0 {
			io.CopyN(upstream, buf, int64(buf.Reader.Buffered()))
		}
		io.Copy(upstream, client)
		upstream.Close()
	})
	wg.Go(func() {
		io.Copy(client, upstream)
		client.Close()
	})
	wg.Wait()
}

// connect opens a connection to host:port for a CONNECT tunnel, through the
// user's proxy when one applies to HTTPS (the browser tunnels HTTPS and
// WebSockets alike).
func (p *browserProxy) connect(ctx context.Context, hostPort string) (net.Conn, error) {
	req := (&http.Request{URL: &url.URL{Scheme: "https", Host: hostPort}, Header: http.Header{}}).WithContext(ctx)
	up, err := p.f.proxy(req)
	if err != nil {
		return nil, err
	}
	if up == nil {
		return p.f.dial(ctx, "tcp", hostPort)
	}
	if err := p.f.checkURL(req); err != nil {
		return nil, err
	}
	return tunnelVia(ctx, up, hostPort)
}

// tunnelVia asks an HTTP or HTTPS proxy for a tunnel to hostPort.
func tunnelVia(ctx context.Context, proxy *url.URL, hostPort string) (net.Conn, error) {
	addr := proxy.Host
	if proxy.Port() == "" {
		addr = net.JoinHostPort(proxy.Hostname(), map[string]string{"http": "80", "https": "443"}[proxy.Scheme])
	}
	c, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	switch proxy.Scheme {
	case "http":
	case "https":
		tc := tls.Client(c, &tls.Config{ServerName: proxy.Hostname()})
		if err := tc.HandshakeContext(ctx); err != nil {
			c.Close()
			return nil, err
		}
		c = tc
	default:
		c.Close()
		return nil, fmt.Errorf("proxy scheme %q is not supported when rendering", proxy.Scheme)
	}
	if d, ok := ctx.Deadline(); ok {
		c.SetDeadline(d)
	}
	req := "CONNECT " + hostPort + " HTTP/1.1\r\nHost: " + hostPort + "\r\n"
	if u := proxy.User; u != nil {
		pw, _ := u.Password()
		req += "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(u.Username()+":"+pw)) + "\r\n"
	}
	br := bufio.NewReader(c)
	resp, err := func() (*http.Response, error) {
		if _, err := io.WriteString(c, req+"\r\n"); err != nil {
			return nil, err
		}
		return http.ReadResponse(br, nil)
	}()
	if err != nil {
		c.Close()
		return nil, err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		c.Close()
		return nil, fmt.Errorf("proxy refused the tunnel: %s", resp.Status)
	}
	c.SetDeadline(time.Time{})
	return &bufferedConn{Conn: c, r: br}, nil
}

// bufferedConn reads first what the proxy sent after its response.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(b []byte) (int, error) { return c.r.Read(b) }

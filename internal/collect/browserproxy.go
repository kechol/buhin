// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// browserProxy is the HTTP proxy the browser sends all its traffic through
// (spec §4.4). It connects with Fetcher.dial, so every connection the
// browser makes, from any frame, worker or WebSocket, goes to an address
// the destination rule allows, and names are resolved only here.
type browserProxy struct {
	f   *Fetcher
	ln  net.Listener
	srv *http.Server
	tr  *http.Transport
}

func startBrowserProxy(f *Fetcher) (*browserProxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &browserProxy{f: f, ln: ln, tr: &http.Transport{
		DialContext:         f.dial,
		DisableCompression:  true,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}}
	p.srv = &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go p.srv.Serve(ln)
	return p, nil
}

// URL is the proxy address for the browser's --proxy-server.
func (p *browserProxy) URL() string { return "http://" + p.ln.Addr().String() }

func (p *browserProxy) Close() {
	p.srv.Close()
	p.tr.CloseIdleConnections()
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
	resp, err := p.tr.RoundTrip(out)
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
	upstream, err := p.f.dial(ctx, "tcp", r.Host)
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

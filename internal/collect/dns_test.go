// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/evidence"
	"github.com/miekg/dns"
)

// testResolver serves fixed records on a loopback UDP port.
func testResolver(t *testing.T, zone map[string][]string, fail map[string]int) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(req)
		q := req.Question[0]
		key := dns.TypeToString[q.Qtype] + " " + q.Name
		if rcode, ok := fail[key]; ok {
			m.Rcode = rcode
		}
		for _, rr := range zone[key] {
			r, err := dns.NewRR(rr)
			if err != nil {
				t.Error(err)
				continue
			}
			m.Answer = append(m.Answer, r)
		}
		w.WriteMsg(m)
	})}
	started := make(chan struct{})
	srv.NotifyStartedFunc = func() { close(started) }
	go srv.ActivateAndServe()
	<-started
	t.Cleanup(func() { srv.Shutdown() })
	return pc.LocalAddr().String()
}

func TestDNSEvidence(t *testing.T) {
	addr := testResolver(t, map[string][]string{
		"A www.example.com.": {
			"www.example.com. 60 IN CNAME www.example.com.cdn.cloudflare.net.",
			"www.example.com.cdn.cloudflare.net. 60 IN A 104.16.1.1",
		},
		"AAAA www.example.com.":  {"www.example.com. 60 IN AAAA 2606:4700::6810:101"},
		"CNAME www.example.com.": {"www.example.com. 60 IN CNAME www.example.com.cdn.cloudflare.net."},
		"NS example.com.":        {"example.com. 60 IN NS Ada.NS.Cloudflare.com."},
		"MX example.com.":        {"example.com. 60 IN MX 1 aspmx.l.google.com."},
		"TXT example.com.":       {`example.com. 60 IN TXT "v=spf1 include:_spf.google.com " "~all"`},
		"CAA example.com.":       {`example.com. 60 IN CAA 0 issue "letsencrypt.org"`},
	}, map[string]int{"TXT www.example.com.": dns.RcodeServerFailure})
	c := &DNSClient{Servers: []string{addr}}
	ev, warnings := c.Evidence(context.Background(), "www.example.com", "example.com")
	var got []string
	for _, e := range ev {
		got = append(got, e.In+"="+e.Value+"@"+e.URL)
		if e.Mode != evidence.Passive || e.Scope != evidence.FirstParty {
			t.Errorf("%v", e)
		}
	}
	want := []string{
		"dns.cname=www.example.com.cdn.cloudflare.net@dns:www.example.com",
		"dns.a=104.16.1.1@dns:www.example.com",
		"dns.aaaa=2606:4700::6810:101@dns:www.example.com",
		"dns.ns=ada.ns.cloudflare.com@dns:example.com",
		"dns.mx=aspmx.l.google.com@dns:example.com",
		"dns.txt=v=spf1 include:_spf.google.com ~all@dns:example.com",
		`dns.caa=0 issue "letsencrypt.org"@dns:example.com`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "TXT www.example.com: server returned SERVFAIL") {
		t.Errorf("warnings %v", warnings)
	}
}

func TestDNSUnreachableIsWarning(t *testing.T) {
	pc, _ := net.ListenPacket("udp", "127.0.0.1:0")
	addr := pc.LocalAddr().String()
	pc.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ev, warnings := (&DNSClient{Servers: []string{addr}}).Evidence(ctx, "example.com", "example.com")
	if len(ev) != 0 || len(warnings) != len(hostTypes) {
		t.Fatalf("ev %v warnings %v", ev, warnings)
	}
	if ev, w := (&DNSClient{Servers: []string{addr}}).Evidence(ctx, "192.0.2.1", ""); ev != nil || w != nil {
		t.Fatal("an IP target was queried")
	}
}

func TestTLSEvidence(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	r, err := NewFetcher(HTTPOptions{Deny: noDeny, Insecure: true}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ev, _ := TLSEvidence(r, "127.0.0.1")
	var got []string
	for _, e := range ev {
		got = append(got, e.In+"="+e.Value)
	}
	// httptest's certificate: issuer O=Acme Co, SAN example.com, 127.0.0.1, ::1.
	if !slices.Contains(got, "tls.cert.issuer=O=Acme Co") || !slices.Contains(got, "tls.cert.san=example.com") || !slices.Contains(got, "tls.cert.san=127.0.0.1") {
		t.Fatalf("got %v", got)
	}
}

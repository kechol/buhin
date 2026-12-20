// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/kechol/buhin/internal/evidence"
	"github.com/miekg/dns"
)

// dnsTimeout bounds one DNS exchange.
const dnsTimeout = 5 * time.Second

// DNSClient queries recursive resolvers for the records of spec §5.2.
type DNSClient struct {
	// Servers are host:port addresses of recursive resolvers, tried in
	// order.
	Servers []string
}

// SystemDNS reads the resolvers from /etc/resolv.conf.
func SystemDNS() (*DNSClient, error) {
	conf, err := dns.ClientConfigFromFile("/etc/resolv.conf")
	if err != nil {
		return nil, fmt.Errorf("no resolver configuration: %w", err)
	}
	c := &DNSClient{}
	for _, s := range conf.Servers {
		c.Servers = append(c.Servers, net.JoinHostPort(s, conf.Port))
	}
	if len(c.Servers) == 0 {
		return nil, errors.New("no resolver configured")
	}
	return c, nil
}

var hostTypes = []uint16{dns.TypeA, dns.TypeAAAA, dns.TypeCNAME, dns.TypeNS, dns.TypeMX, dns.TypeTXT, dns.TypeCAA}
var domainTypes = []uint16{dns.TypeNS, dns.TypeMX, dns.TypeTXT, dns.TypeCAA}

// Evidence queries host for A, AAAA, CNAME, NS, MX, TXT and CAA, and the
// registrable domain for NS, MX, TXT and CAA when it differs. Failures
// become warnings; the evidence that was found is kept.
func (c *DNSClient) Evidence(ctx context.Context, host, domain string) (out []evidence.Evidence, warnings []string) {
	if _, err := netip.ParseAddr(host); err == nil || host == "" {
		return nil, nil
	}
	type query struct {
		name  string
		qtype uint16
	}
	var queries []query
	for _, t := range hostTypes {
		queries = append(queries, query{host, t})
	}
	if domain != "" && domain != host {
		for _, t := range domainTypes {
			queries = append(queries, query{domain, t})
		}
	}
	answers := make([][]dns.RR, len(queries))
	errs := make([]error, len(queries))
	var wg sync.WaitGroup
	for i, q := range queries {
		wg.Go(func() { answers[i], errs[i] = c.exchange(ctx, q.name, q.qtype) })
	}
	wg.Wait()
	seen := map[[2]string]bool{}
	for i, q := range queries {
		if errs[i] != nil {
			warnings = append(warnings, fmt.Sprintf("DNS %s %s: %v", dns.TypeToString[q.qtype], q.name, errs[i]))
			continue
		}
		for _, rr := range answers[i] {
			in, value := recordEvidence(rr)
			// A and AAAA answers carry the CNAME chain; CNAME is kept from
			// whichever query returned it.
			if in == "" || rr.Header().Rrtype != q.qtype && rr.Header().Rrtype != dns.TypeCNAME {
				continue
			}
			if key := [2]string{in, value}; !seen[key] {
				seen[key] = true
				out = append(out, evidence.Evidence{In: in, Value: value, URL: "dns:" + q.name, Scope: evidence.FirstParty, Mode: evidence.Passive})
			}
		}
	}
	return out, warnings
}

// recordEvidence returns the selector and value of a record.
func recordEvidence(rr dns.RR) (in, value string) {
	name := func(s string) string { return strings.ToLower(strings.TrimSuffix(s, ".")) }
	switch r := rr.(type) {
	case *dns.A:
		return "dns.a", r.A.String()
	case *dns.AAAA:
		return "dns.aaaa", r.AAAA.String()
	case *dns.CNAME:
		return "dns.cname", name(r.Target)
	case *dns.NS:
		return "dns.ns", name(r.Ns)
	case *dns.MX:
		return "dns.mx", name(r.Mx)
	case *dns.TXT:
		return "dns.txt", strings.Join(r.Txt, "")
	case *dns.CAA:
		return "dns.caa", fmt.Sprintf("%d %s %q", r.Flag, r.Tag, r.Value)
	}
	return "", ""
}

// exchange sends one recursive query, retrying over TCP when the UDP answer
// is truncated and moving to the next server on a network error.
func (c *DNSClient) exchange(ctx context.Context, name string, qtype uint16) ([]dns.RR, error) {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), qtype)
	m.SetEdns0(4096, false)
	var lastErr error
	for _, server := range c.Servers {
		for _, network := range []string{"udp", "tcp"} {
			client := &dns.Client{Net: network, Timeout: dnsTimeout}
			r, _, err := client.ExchangeContext(ctx, m, server)
			if err != nil {
				lastErr = err
				break
			}
			if r.Truncated && network == "udp" {
				continue
			}
			switch r.Rcode {
			case dns.RcodeSuccess, dns.RcodeNameError:
				return r.Answer, nil
			}
			return nil, fmt.Errorf("server returned %s", dns.RcodeToString[r.Rcode])
		}
	}
	return nil, lastErr
}

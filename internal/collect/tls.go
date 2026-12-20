// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"fmt"

	"github.com/kechol/buhin/internal/evidence"
)

// maxSANs bounds the SAN entries recorded; shared CDN certificates can list
// hundreds of unrelated names.
const maxSANs = 100

// TLSEvidence records the issuer and SAN of the leaf certificate of the
// connection that served the page.
func TLSEvidence(resp *Response, domain string) (out []evidence.Evidence, warnings []string) {
	if resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return nil, nil
	}
	cert := resp.TLS.PeerCertificates[0]
	scope := evidence.ScopeOf(domain, resp.URL)
	add := func(in, value string) {
		out = append(out, evidence.Evidence{In: in, Value: value, URL: resp.URL, Scope: scope, Mode: evidence.Passive})
	}
	add("tls.cert.issuer", cert.Issuer.String())
	sans := cert.DNSNames
	for _, ip := range cert.IPAddresses {
		sans = append(sans, ip.String())
	}
	if len(sans) > maxSANs {
		warnings = append(warnings, fmt.Sprintf("certificate of %s lists %d SAN entries; recorded the first %d", resp.URL, len(sans), maxSANs))
		sans = sans[:maxSANs]
	}
	for _, s := range sans {
		add("tls.cert.san", s)
	}
	return out, warnings
}

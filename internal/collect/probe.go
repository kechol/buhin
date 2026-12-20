// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kechol/buhin/internal/evidence"
)

// RobotsAgent is the product token buhin looks for in robots.txt.
const RobotsAgent = "buhin"

// Probe sends the active-mode requests of one target (spec §4.1): JARM when
// pageURL is HTTPS, then a GET to each rule path and one to a nonexistent
// path for the error page, on the origin of pageURL, skipping what
// robots.txt disallows. robots is the
// robots.txt the assets step fetched, or nil when it got none; it is then
// requested again here, and a server error or no response disallows
// everything (RFC 9309 §2.3.1). A response to a rule path becomes evidence
// when its status is below 400; the error page always does. sent lists
// each request and its outcome.
func Probe(ctx context.Context, f *Fetcher, pageURL, targetURL string, robots *string, paths []string) (ev []evidence.Evidence, sent, warnings []string) {
	u, err := url.Parse(pageURL)
	if err != nil {
		return nil, nil, []string{fmt.Sprintf("active: %v", err)}
	}
	origin := (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
	domain := evidence.RegistrableDomain(u.Hostname())
	if u.Scheme == "https" {
		port, _ := strconv.Atoi(cmp.Or(u.Port(), "443"))
		hostPort := net.JoinHostPort(u.Hostname(), strconv.Itoa(port))
		if h, err := JARM(ctx, f, u.Hostname(), port); err != nil {
			sent = append(sent, fmt.Sprintf("JARM %s: %v", hostPort, err))
			warnings = append(warnings, fmt.Sprintf("active: JARM of %s: %v", hostPort, err))
		} else {
			sent = append(sent, fmt.Sprintf("JARM %s: %s", hostPort, h))
			ev = append(ev, evidence.Evidence{In: "tls.jarm", Value: h, URL: origin, Scope: evidence.FirstParty, Mode: evidence.Active})
		}
	}
	if robots == nil {
		r, err := f.GetFor(ctx, origin+"/robots.txt", targetURL)
		switch {
		case err != nil || r.StatusCode >= http.StatusInternalServerError:
			reason := "no response"
			if err == nil {
				reason = fmt.Sprintf("status %d", r.StatusCode)
			}
			sent = append(sent, fmt.Sprintf("GET %s/robots.txt: %s", origin, reason))
			return ev, sent, append(warnings, fmt.Sprintf("active: robots.txt unreachable (%s); no probes sent", reason))
		case r.StatusCode == http.StatusOK:
			body := string(r.Body)
			robots = &body
		}
		sent = append(sent, fmt.Sprintf("GET %s/robots.txt: %d", origin, r.StatusCode))
	}
	var rules []robotsRule
	if robots != nil {
		rules = robotsRules(*robots, RobotsAgent)
	}
	var nonce [8]byte
	rand.Read(nonce[:])
	errorPath := "/buhin-" + hex.EncodeToString(nonce[:])
	for _, p := range slices.Concat(paths, []string{errorPath}) {
		target := origin + p
		if !robotsAllows(rules, p) {
			sent = append(sent, fmt.Sprintf("skipped %s: disallowed by robots.txt", target))
			continue
		}
		r, err := f.GetFor(ctx, target, targetURL)
		if err != nil {
			sent = append(sent, fmt.Sprintf("GET %s: %v", target, err))
			warnings = append(warnings, fmt.Sprintf("active: %s: %v", target, err))
			continue
		}
		sent = append(sent, fmt.Sprintf("GET %s: %d", target, r.StatusCode))
		if p != errorPath && r.StatusCode >= http.StatusBadRequest {
			continue
		}
		scope := evidence.ScopeOf(domain, r.URL)
		ev = append(ev, evidence.Evidence{In: "probe.body", Path: p, Value: string(r.Body), URL: r.URL, Scope: scope, Mode: evidence.Active})
		for name, values := range r.Header {
			for _, v := range values {
				ev = append(ev, evidence.Evidence{In: "probe.header", Name: strings.ToLower(name), Path: p, Value: v, URL: r.URL, Scope: scope, Mode: evidence.Active})
			}
		}
	}
	return ev, sent, warnings
}

// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/kechol/buhin/internal/evidence"
)

// RobotsAgent is the product token buhin looks for in robots.txt.
const RobotsAgent = "buhin"

// Probe sends the active-mode requests of one target (spec §4.1): JARM when
// pageURL is HTTPS, then a GET to each rule path and one to a nonexistent
// path for the error page, on the origin of pageURL, skipping what
// robots.txt disallows. robots.txt is the one the assets step fetched; a
// server error or no response disallows everything (RFC 9309 §2.3.1). A
// response to a rule path becomes evidence when its status is below 400;
// the error page always does. sent lists each request and its outcome.
func Probe(ctx context.Context, f *Fetcher, pageURL, targetURL string, paths []string) (ev []evidence.Evidence, sent, warnings []string) {
	u, err := url.Parse(pageURL)
	origin := originURL(pageURL, "")
	if err != nil || origin == "" {
		return nil, nil, []string{fmt.Sprintf("active: cannot probe %s", pageURL)}
	}
	note := func(warning, line string) {
		sent = append(sent, line)
		if warning != "" {
			warnings = append(warnings, "active: "+warning)
		}
	}
	domain := evidence.RegistrableDomain(u.Hostname())
	if u.Scheme == "https" {
		hp := hostPort(u)
		if h, err := JARM(ctx, f, hp); err != nil {
			note(fmt.Sprintf("JARM of %s: %v", hp, err), fmt.Sprintf("JARM %s: %v", hp, err))
		} else {
			note("", fmt.Sprintf("JARM %s: %s", hp, h))
			ev = append(ev, evidence.Evidence{In: "tls.jarm", Value: h, URL: origin, Scope: evidence.FirstParty, Mode: evidence.Active})
		}
	}
	robots := f.robots(ctx, origin, targetURL)
	if robots.err != nil || robots.status >= http.StatusInternalServerError {
		reason := fmt.Sprintf("status %d", robots.status)
		if robots.err != nil {
			reason = robots.err.Error()
		}
		note(fmt.Sprintf("robots.txt unreachable (%s); no probes sent", reason), fmt.Sprintf("robots.txt %s/robots.txt: %s", origin, reason))
		return ev, sent, warnings
	}
	var rules []robotsRule
	if robots.status == http.StatusOK {
		rules = robotsRules(robots.body, RobotsAgent)
	}
	var nonce [8]byte
	rand.Read(nonce[:])
	errorPath := "/buhin-" + hex.EncodeToString(nonce[:])
	for _, p := range slices.Concat(paths, []string{errorPath}) {
		target := origin + p
		if t, err := url.Parse(target); !strings.HasPrefix(p, "/") || err != nil || t.Host != u.Host || t.User != nil {
			note(fmt.Sprintf("probe path %q is not a path on %s; not sent", p, origin), fmt.Sprintf("skipped %q: not a path on %s", p, origin))
			continue
		}
		if !robotsAllows(rules, p) {
			note("", fmt.Sprintf("skipped %s: disallowed by robots.txt", target))
			continue
		}
		r, err := f.GetFor(ctx, target, targetURL)
		if err != nil {
			note(fmt.Sprintf("%s: %v", target, err), fmt.Sprintf("GET %s: %v", target, err))
			continue
		}
		note("", fmt.Sprintf("GET %s: %d", target, r.StatusCode))
		if p != errorPath && r.StatusCode >= http.StatusBadRequest {
			continue
		}
		scope := evidence.ScopeOf(domain, r.URL)
		ev = append(ev, evidence.Evidence{In: "probe.body", Path: p, Value: string(r.Body), URL: r.URL, Scope: scope, Mode: evidence.Active})
		ev = append(ev, headerEvidence("probe.header", r.Header, p, r.URL, scope, evidence.Active)...)
	}
	return ev, sent, warnings
}

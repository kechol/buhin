// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/kechol/buhin/internal/evidence"
)

// Options configures the collection of one run.
type Options struct {
	Fetcher *Fetcher
	// DNS is nil when no resolver is configured; DNSError says why.
	DNS      *DNSClient
	DNSError error
	Assets   AssetLimits
	// Browser renders the page with --render; nil otherwise. Globals are
	// the js.global paths to read there and DOMQueries the html.dom queries
	// to evaluate in its frames.
	Browser    *Browser
	Globals    []string
	DOMQueries [][2]string
}

// Collection is everything collected from one target, before redaction.
type Collection struct {
	Target     string
	FinalURL   string
	Status     string
	Error      string
	StatusCode int
	HTML       string
	// RenderedHTML is the DOM after rendering, with --render.
	RenderedHTML string
	Evidence     []evidence.Evidence
	Warnings     []string
}

var schemePrefix = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)

// NormalizeTarget adds https:// to a target without a scheme.
func NormalizeTarget(input string) (string, error) {
	t := strings.TrimSpace(input)
	if !schemePrefix.MatchString(t) {
		t = "https://" + t
	}
	u, err := url.Parse(t)
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return "", fmt.Errorf("%q is not an http or https URL", input)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), nil
}

// Collect runs the passive and assets collection of spec §4.1 on target, a
// normalized URL. DNS runs alongside the page fetch; the assets follow the
// HTML. A failed page fetch makes the status error, or blocked when the
// server reset the request, but the DNS evidence is still returned.
func Collect(ctx context.Context, target string, o Options) *Collection {
	c := &Collection{Target: target, Status: evidence.StatusOK}
	u, _ := url.Parse(target)
	host := u.Hostname()
	targetDomain := evidence.RegistrableDomain(host)

	var dnsEv []evidence.Evidence
	var dnsWarn []string
	var wg sync.WaitGroup
	if o.DNS != nil {
		wg.Go(func() { dnsEv, dnsWarn = o.DNS.Evidence(ctx, host, targetDomain) })
	} else if o.DNSError != nil {
		dnsWarn = []string{fmt.Sprintf("DNS skipped: %v", o.DNSError)}
	}

	resp, err := o.Fetcher.Get(ctx, target)
	var rendered *Rendered
	var renderErr error
	switch {
	case err != nil && resetByServer(err, target):
		c.Status = evidence.StatusBlocked
		c.Warnings = append(c.Warnings, fmt.Sprintf("the server reset the request: %v", err))
	case err != nil:
		c.Status, c.Error = evidence.StatusError, err.Error()
	default:
		// Rendering needs only the target, so it runs while the page and
		// its assets are collected; a blocked page is not rendered.
		if o.Browser != nil && !Blocked(resp.StatusCode, resp.Body) {
			wg.Go(func() { rendered, renderErr = o.Browser.Render(ctx, target, resp.URL, o.Globals, o.DOMQueries) })
		}
		c.collectPage(ctx, resp, o)
	}
	wg.Wait()
	switch {
	case renderErr != nil:
		c.Warnings = append(c.Warnings, fmt.Sprintf("render: %v", renderErr))
	case rendered != nil:
		c.RenderedHTML = rendered.HTML
		c.Evidence = append(c.Evidence, rendered.Evidence...)
		c.Warnings = append(c.Warnings, rendered.Warnings...)
	}
	c.Evidence = append(c.Evidence, dnsEv...)
	c.Warnings = append(c.Warnings, dnsWarn...)
	return c
}

func (c *Collection) collectPage(ctx context.Context, resp *Response, o Options) {
	c.FinalURL = resp.URL
	c.StatusCode = resp.StatusCode
	c.Warnings = append(c.Warnings, resp.Warnings...)
	if Blocked(resp.StatusCode, resp.Body) {
		c.Status = evidence.StatusBlocked
	}
	// Scope follows the site that served the page, which may differ from
	// the target after a redirect.
	final, _ := url.Parse(resp.URL)
	domain := evidence.RegistrableDomain(final.Hostname())
	c.Evidence = append(c.Evidence, HTTPEvidence(resp, evidence.FirstParty)...)
	tlsEv, tlsWarn := TLSEvidence(resp, domain)
	c.Evidence = append(c.Evidence, tlsEv...)
	c.Warnings = append(c.Warnings, tlsWarn...)
	if !isHTML(resp) {
		return
	}
	page := ParseHTML(resp.Body, resp.Header.Get("Content-Type"), resp.URL, domain)
	c.HTML = page.Source
	c.Evidence = append(c.Evidence, page.Evidence...)
	if c.Status == evidence.StatusBlocked {
		return
	}
	assetEv, assetWarn := o.Fetcher.Assets(ctx, page, resp.URL, c.Target, domain, o.Assets)
	c.Evidence = append(c.Evidence, assetEv...)
	c.Warnings = append(c.Warnings, assetWarn...)
}

func isHTML(resp *Response) bool {
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct == "" {
		return len(resp.Body) > 0
	}
	return strings.Contains(ct, "html")
}

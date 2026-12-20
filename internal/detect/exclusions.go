// SPDX-License-Identifier: GPL-3.0-only

package detect

import (
	"strings"

	"github.com/kechol/buhin/internal/evidence"
)

// Evidence that never counts as unexplained (spec §7.1 step 7): standard
// headers and meta names that say nothing about the technology, and whole
// bodies whose interesting parts are extracted for AI separately.
var (
	standardHeaders = setOf(
		"accept-ranges", "access-control-allow-credentials", "access-control-allow-headers",
		"access-control-allow-methods", "access-control-allow-origin", "access-control-expose-headers",
		"access-control-max-age", "age", "alt-svc", "cache-control", "connection", "content-disposition",
		"content-encoding", "content-language", "content-length", "content-location", "content-security-policy",
		"content-security-policy-report-only", "content-type", "cross-origin-embedder-policy",
		"cross-origin-opener-policy", "cross-origin-resource-policy", "date", "etag", "expect-ct", "expires",
		"keep-alive", "last-modified", "link", "location", "nel", "origin-agent-cluster", "permissions-policy",
		"pragma", "referrer-policy", "report-to", "reporting-endpoints", "retry-after", "server-timing",
		"set-cookie", "strict-transport-security", "timing-allow-origin", "transfer-encoding", "vary",
		"x-content-type-options", "x-dns-prefetch-control", "x-download-options", "x-frame-options",
		"x-permitted-cross-domain-policies", "x-xss-protection",
	)
	standardMeta = setOf(
		"application-name", "author", "color-scheme", "description", "format-detection", "keywords",
		"referrer", "robots", "theme-color", "viewport", "googlebot", "msapplication-tilecolor",
		"msapplication-tileimage", "apple-mobile-web-app-capable", "apple-mobile-web-app-status-bar-style",
		"apple-mobile-web-app-title", "mobile-web-app-capable", "csrf-token", "csrf-param",
	)
	bodySelectors = setOf(
		"html.raw", "html.text", "html.script.inline", "html.dom", "css.rule", "asset.bundle",
		"asset.file", "page.url", "probe.body",
	)
)

func setOf(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, i := range items {
		m[i] = true
	}
	return m
}

// Excluded reports whether x is on the exclusion list.
func Excluded(x evidence.Evidence) bool {
	switch {
	case bodySelectors[x.In]:
		return true
	case x.In == "http.header" || x.In == "probe.header":
		return standardHeaders[x.Name]
	case x.In == "html.meta":
		return standardMeta[x.Name] || strings.HasPrefix(x.Name, "og:") || strings.HasPrefix(x.Name, "twitter:") ||
			strings.HasPrefix(x.Name, "article:") || strings.HasPrefix(x.Name, "fb:")
	}
	return false
}

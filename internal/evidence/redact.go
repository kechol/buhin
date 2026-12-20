// SPDX-License-Identifier: GPL-3.0-only

package evidence

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/kechol/buhin/internal/config"
)

var (
	jwtPattern   = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	tokenPattern = regexp.MustCompile(fmt.Sprintf(`[A-Za-z0-9_-]{%d,}`, config.TokenMinLength))
	// userinfoPattern matches the user:password@ part of a URL, up to the
	// last '@' of the authority as url.Parse reads it.
	userinfoPattern = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^/?#\s]*@`)
)

// Redactor removes the information of spec §5.3. It is applied when evidence
// is recorded, so a live scan, a bundle and an LLM request see the same values.
type Redactor struct {
	secrets []string
}

// NewRedactor redacts, in addition to the fixed rules, the values passed
// with -H: each whole value, each cookie value of a Cookie header and the
// credentials of an Authorization header, when at least
// config.SecretMinLength long.
func NewRedactor(headers []string) *Redactor {
	r := &Redactor{}
	add := func(v string) {
		if v = strings.TrimSpace(v); len(v) >= config.SecretMinLength && !slices.Contains(r.secrets, v) {
			r.secrets = append(r.secrets, v)
		}
	}
	for _, h := range headers {
		name, v, ok := strings.Cut(h, ":")
		if !ok {
			continue
		}
		add(v)
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "cookie":
			for _, c := range strings.Split(v, ";") {
				_, value, _ := strings.Cut(c, "=")
				add(value)
			}
		case "authorization", "proxy-authorization":
			_, cred, _ := strings.Cut(strings.TrimSpace(v), " ")
			add(cred)
		}
	}
	// Replace longer secrets first so that one containing another is
	// redacted whole.
	slices.SortFunc(r.secrets, func(a, b string) int { return len(b) - len(a) })
	return r
}

// secretHeaders are header names whose whole value is redacted.
var secretHeaders = []string{"authorization", "proxy-authorization", "cookie"}

// Evidence returns e with its value redacted.
func (r *Redactor) Evidence(e Evidence) Evidence {
	header := strings.HasSuffix(e.In, ".header")
	switch {
	case e.In == "http.cookie":
		e.Value = CookieShape(e.Value)
	case header && slices.ContainsFunc(secretHeaders, func(h string) bool { return strings.EqualFold(e.Name, h) }):
		e.Value = "[redacted]"
	case header && strings.EqualFold(e.Name, "set-cookie"):
		e.Value = setCookieShape(e.Value)
	default:
		e.Value = r.Text(e.Value)
	}
	e.Path = r.Text(e.Path)
	e.URL = r.Text(e.URL)
	return e
}

// Bundle redacts the parts of a bundle that are not evidence: the stored
// HTML and the manifest's URLs, error and warnings.
func (r *Redactor) Bundle(b *Bundle) {
	b.HTML = r.Text(b.HTML)
	b.RenderedHTML = r.Text(b.RenderedHTML)
	m := &b.Manifest
	m.Input, m.Target, m.FinalURL, m.Error = r.Text(m.Input), r.Text(m.Target), r.Text(m.FinalURL), r.Text(m.Error)
	for i, w := range m.Warnings {
		m.Warnings[i] = r.Text(w)
	}
}

// setCookieShape keeps the cookie name and attributes of a Set-Cookie value
// and replaces the cookie value with its shape.
func setCookieShape(v string) string {
	pair, attrs, _ := strings.Cut(v, ";")
	name, value, ok := strings.Cut(pair, "=")
	if !ok {
		return CookieShape(v)
	}
	out := name + "=" + CookieShape(value)
	if attrs != "" {
		out += ";" + attrs
	}
	return out
}

// Text redacts -H values, URL credentials, JWTs, email addresses and
// token-like strings.
func (r *Redactor) Text(s string) string {
	for _, secret := range r.secrets {
		s = strings.ReplaceAll(s, secret, "[redacted]")
	}
	s = userinfoPattern.ReplaceAllString(s, "${1}[redacted]@")
	s = jwtPattern.ReplaceAllString(s, "[redacted-jwt]")
	s = emailPattern.ReplaceAllString(s, "[redacted-email]")
	return tokenPattern.ReplaceAllStringFunc(s, func(m string) string {
		if strings.ContainsFunc(m, unicode.IsDigit) && strings.ContainsFunc(m, unicode.IsLetter) {
			return "[redacted-token]"
		}
		return m
	})
}

// CookieShape keeps only the length and character classes of a cookie value,
// for example "[redacted len=32 chars=a0]" (a: lower case, A: upper case,
// 0: digits, _: anything else).
func CookieShape(v string) string {
	if v == "" {
		return ""
	}
	var classes [4]bool
	for _, c := range v {
		switch {
		case unicode.IsLower(c):
			classes[0] = true
		case unicode.IsUpper(c):
			classes[1] = true
		case unicode.IsDigit(c):
			classes[2] = true
		default:
			classes[3] = true
		}
	}
	var b strings.Builder
	for i, mark := range "aA0_" {
		if classes[i] {
			b.WriteRune(mark)
		}
	}
	return fmt.Sprintf("[redacted len=%d chars=%s]", len(v), b.String())
}

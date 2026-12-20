// SPDX-License-Identifier: GPL-3.0-only

package evidence

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/kechol/buhin/internal/config"
)

var (
	jwtPattern   = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	tokenPattern = regexp.MustCompile(fmt.Sprintf(`[A-Za-z0-9_-]{%d,}`, config.TokenMinLength))
)

// Redactor removes the information of spec §5.3. It is applied when evidence
// is recorded, so a live scan, a bundle and an LLM request see the same values.
type Redactor struct {
	secrets []string
}

// NewRedactor redacts, in addition to the fixed rules, every value passed
// with -H.
func NewRedactor(headers []string) *Redactor {
	r := &Redactor{}
	for _, h := range headers {
		if _, v, ok := strings.Cut(h, ":"); ok {
			if v = strings.TrimSpace(v); v != "" {
				r.secrets = append(r.secrets, v)
			}
		}
	}
	return r
}

// Evidence returns e with its value redacted.
func (r *Redactor) Evidence(e Evidence) Evidence {
	switch {
	case e.In == "http.cookie":
		e.Value = CookieShape(e.Value)
	case strings.HasSuffix(e.In, ".header") && strings.EqualFold(e.Name, "authorization"):
		e.Value = "[redacted]"
	default:
		e.Value = r.Text(e.Value)
	}
	e.URL = r.Text(e.URL)
	return e
}

// Text redacts -H values, JWTs, email addresses and token-like strings.
func (r *Redactor) Text(s string) string {
	for _, secret := range r.secrets {
		s = strings.ReplaceAll(s, secret, "[redacted]")
	}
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

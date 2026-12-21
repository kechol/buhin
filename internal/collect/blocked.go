// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/http2"
)

// challengeMarkers appear only on bot-protection challenge pages, so they
// mean blocked whatever the status code.
var challengeMarkers = []string{
	"cf-chl-", "cf_chl_opt", "challenges.cloudflare.com/cdn-cgi/challenge-platform",
	"captcha-delivery.com",
	"incapsula incident id",
	"px-captcha", "/_pxcaptcha",
	"token.awswaf.com", "awswafcookiedomainlist",
	"/_sec/cp_challenge/",
}

// captchaMarkers can also appear on ordinary pages (a contact form with a
// CAPTCHA), so they mean blocked only with a blocking status code.
var captchaMarkers = []string{
	"<title>just a moment...</title>", "<title>attention required!", "<title>access denied</title>",
	"g-recaptcha", "h-captcha", "hcaptcha.com", "cf-turnstile", "geo.captcha-delivery.com",
	// Imperva also loads this script on ordinary pages.
	"_incapsula_resource",
}

// Blocked reports whether a response is a bot-protection block (spec §4.3).
func Blocked(status int, body []byte) bool {
	lower := strings.ToLower(string(body))
	has := func(markers []string) bool {
		return slices.ContainsFunc(markers, func(m string) bool { return strings.Contains(lower, m) })
	}
	if has(challengeMarkers) {
		return true
	}
	switch status {
	case http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return has(captchaMarkers)
	}
	return false
}

// resetByServer reports whether err is the server resetting the HTTP/2
// stream of the request for target itself, before any redirect (spec §4.3).
func resetByServer(err error, target string) bool {
	var ue *url.Error
	var se http2.StreamError
	// The sentinel marking a reset sent by the peer is unexported; its text
	// tells it from a stream error the client raised itself.
	return errors.As(err, &ue) && ue.URL == target &&
		errors.As(err, &se) && se.Cause != nil && se.Cause.Error() == "received from peer"
}

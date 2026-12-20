// SPDX-License-Identifier: GPL-3.0-only

package collect

import "testing"

func TestBlocked(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   bool
	}{
		{403, `<title>Just a moment...</title>`, true},
		{200, `<script src="/cdn-cgi/challenge-platform/h/b/orchestrate/chl_page/v1"></script><div id="cf-chl-widget">`, true},
		{200, `<script src="https://geo.captcha-delivery.com/captcha/"></script>`, true},
		{200, `<form><div class="g-recaptcha"></div></form>`, false},
		{429, `<div class="h-captcha"></div>`, true},
		{403, `<h1>Forbidden</h1>`, false},
		{503, `<h1>Service Unavailable</h1>`, false},
		{200, `<script src="/_Incapsula_Resource?SWJIYLWA=719d34d31c8e3a6e6fffd425f7e032f3"></script><h1>Shop</h1>`, false},
		{403, `<script src="/_Incapsula_Resource?CWUDNSAI=24"></script>`, true},
		{200, `Request unsuccessful. Incapsula incident ID: 123000270123`, true},
	}
	for _, c := range cases {
		if got := Blocked(c.status, []byte(c.body)); got != c.want {
			t.Errorf("Blocked(%d, %q) = %v", c.status, c.body, got)
		}
	}
}

func TestNormalizeTargetScheme(t *testing.T) {
	for in, want := range map[string]string{
		"example.com/r?to=http://other.example": "https://example.com/r?to=http://other.example",
		"http://example.com":                    "http://example.com/",
		"  www.example.com ":                    "https://www.example.com/",
	} {
		if got, err := NormalizeTarget(in); err != nil || got != want {
			t.Errorf("NormalizeTarget(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := NormalizeTarget("ftp://example.com/"); err == nil {
		t.Error("ftp accepted")
	}
}

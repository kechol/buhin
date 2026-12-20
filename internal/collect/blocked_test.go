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
	}
	for _, c := range cases {
		if got := Blocked(c.status, []byte(c.body)); got != c.want {
			t.Errorf("Blocked(%d, %q) = %v", c.status, c.body, got)
		}
	}
}

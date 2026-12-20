// SPDX-License-Identifier: GPL-3.0-only

package collect

import "testing"

func TestRobotsEmptyOwnGroup(t *testing.T) {
	rules := robotsRules("User-agent: buhin\nDisallow:\n\nUser-agent: *\nDisallow: /\n", "buhin")
	if !robotsAllows(rules, "/x") {
		t.Errorf("an empty group for buhin should allow everything, got %v", rules)
	}
}

func TestRobotsAllows(t *testing.T) {
	const body = `# comment
User-agent: *
Disallow: /private
Allow: /private/public
Disallow: /*.php$

User-agent: Other
User-agent: BUHIN
Disallow: /admin
Allow: /admin/ok$
`
	own := robotsRules(body, "buhin")
	for path, want := range map[string]bool{
		"/admin/x":    false,
		"/admin/ok":   true,
		"/admin/ok/x": false,
		"/private":    true, // the * group does not apply to buhin
	} {
		if got := robotsAllows(own, path); got != want {
			t.Errorf("buhin %s: %v, want %v", path, got, want)
		}
	}
	any := robotsRules(body, "someone-else")
	for path, want := range map[string]bool{
		"/private/x":      false,
		"/private/public": true,
		"/index.php":      false,
		"/index.php?x=1":  true,
		"/":               true,
	} {
		if got := robotsAllows(any, path); got != want {
			t.Errorf("* %s: %v, want %v", path, got, want)
		}
	}
	if !robotsAllows(robotsRules("User-agent: *\nDisallow:\n", "buhin"), "/x") {
		t.Error("an empty Disallow disallows")
	}
}

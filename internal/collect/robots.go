// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"strings"
)

// robotsRule is one Allow or Disallow line of the group that applies.
type robotsRule struct {
	allow   bool
	pattern string
}

// robotsRules returns the rules robots.txt gives agent (RFC 9309): the
// groups naming agent, case-insensitively, or else the groups for "*".
func robotsRules(body, agent string) []robotsRule {
	var own, all []robotsRule
	var agents []string
	named := false
	inRules := false
	for line := range strings.Lines(body) {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		switch key {
		case "user-agent":
			if inRules {
				agents, inRules = nil, false
			}
			agents = append(agents, strings.ToLower(value))
			named = named || strings.EqualFold(value, agent)
		case "allow", "disallow":
			inRules = true
			if value == "" {
				continue
			}
			r := robotsRule{allow: key == "allow", pattern: value}
			for _, a := range agents {
				switch a {
				case strings.ToLower(agent):
					own = append(own, r)
				case "*":
					all = append(all, r)
				}
			}
		}
	}
	if named {
		return own
	}
	return all
}

// robotsAllows reports whether rules allow path (with its query): the
// longest matching pattern decides, and Allow wins a tie.
func robotsAllows(rules []robotsRule, path string) bool {
	best, allowed := -1, true
	for _, r := range rules {
		if !robotsMatch(r.pattern, path) {
			continue
		}
		if n := len(r.pattern); n > best || (n == best && r.allow) {
			best, allowed = n, r.allow
		}
	}
	return allowed
}

// robotsMatch matches a pattern with * (any run of characters) and a
// final $ (end of path) against the start of path.
func robotsMatch(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	pattern = strings.TrimSuffix(pattern, "$")
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	rest := path[len(parts[0]):]
	for i, p := range parts[1:] {
		if anchored && i == len(parts)-2 {
			return strings.HasSuffix(rest, p)
		}
		j := strings.Index(rest, p)
		if j < 0 {
			return false
		}
		rest = rest[j+len(p):]
	}
	return !anchored || rest == ""
}

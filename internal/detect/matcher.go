// SPDX-License-Identifier: GPL-3.0-only

package detect

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"

	"github.com/dlclark/regexp2"
	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/rules"
)

// Matcher is a compiled signal operator (spec §6.3).
type Matcher struct {
	op       string
	fold     bool
	text     string
	set      map[string]bool
	re       *regexp.Regexp
	fallback *regexp2.Regexp
	literal  string
	version  string
	versions map[string]string
	ident    string
}

// Compile compiles the operator of one signal (not a group).
func Compile(s *rules.Signal) (*Matcher, error) {
	m := &Matcher{op: s.Operator(), fold: !s.Case, version: s.Version}
	if s.Identifier != nil {
		m.ident = s.Identifier.Value
	}
	norm := m.normalize
	switch m.op {
	case "exists":
	case "equals":
		m.text = norm(*s.Equals)
	case "one_of":
		m.set = make(map[string]bool, len(s.OneOf))
		for _, v := range s.OneOf {
			m.set[norm(v)] = true
		}
		if s.VersionMap != nil {
			m.versions = make(map[string]string, len(s.VersionMap))
			for k, v := range s.VersionMap {
				m.versions[norm(k)] = v
			}
		}
	case "prefix":
		m.text = norm(s.Prefix)
	case "suffix":
		m.text = norm(s.Suffix)
	case "contains":
		m.text = norm(s.Contains)
	case "regex":
		if err := m.compileRegex(s.Regex); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("signal has no operator")
	}
	return m, nil
}

func (m *Matcher) normalize(s string) string {
	if m.fold {
		return strings.ToLower(s)
	}
	return s
}

// compileRegex compiles with RE2 and routes patterns RE2 rejects
// (lookahead, backreferences and so on) to regexp2 in ECMAScript mode.
func (m *Matcher) compileRegex(pattern string) error {
	flags := ""
	if m.fold {
		flags = "(?i)"
	}
	if re, err := regexp.Compile(flags + pattern); err == nil {
		m.re = re
		m.literal = RequiredLiteral(pattern)
		return nil
	}
	opts := regexp2.RegexOptions(regexp2.ECMAScript)
	if m.fold {
		opts |= regexp2.IgnoreCase
	}
	re, err := regexp2.Compile(pattern, opts)
	if err != nil {
		return fmt.Errorf("regex %q compiles with neither RE2 nor the fallback engine: %w", pattern, err)
	}
	re.MatchTimeout = config.FallbackMatchTimeout
	m.fallback = re
	return nil
}

// UsesFallback reports whether the matcher runs on the fallback engine.
func (m *Matcher) UsesFallback() bool { return m.fallback != nil }

// Literal returns the lower-case literal every match must contain, or "".
func (m *Matcher) Literal() string {
	switch m.op {
	case "contains":
		return strings.ToLower(m.text)
	case "regex":
		return m.literal
	}
	return ""
}

// Result is the outcome of matching one value.
type Result struct {
	OK      bool
	Version string
	// Identifier is the expanded identifier value; empty means none.
	Identifier string
	Warning    string
}

// Match applies the operator to value. lower is strings.ToLower(value),
// passed in so that callers matching many signals lower a value only once.
func (m *Matcher) Match(value, lower string) Result {
	v := value
	if m.fold {
		v = lower
	}
	switch m.op {
	case "exists":
		return m.result(value, nil)
	case "equals":
		if v == m.text {
			return m.result(value, nil)
		}
	case "one_of":
		if m.set[v] {
			r := m.result(value, nil)
			if ver, ok := m.versions[v]; ok {
				r.Version = ver
			}
			return r
		}
	case "prefix":
		if strings.HasPrefix(v, m.text) {
			return m.result(value, nil)
		}
	case "suffix":
		if strings.HasSuffix(v, m.text) {
			return m.result(value, nil)
		}
	case "contains":
		if strings.Contains(v, m.text) {
			return m.result(value, nil)
		}
	case "regex":
		if m.literal != "" && !strings.Contains(lower, m.literal) {
			return Result{}
		}
		if m.re != nil {
			if sub := m.re.FindStringSubmatch(value); sub != nil {
				return m.result(value, sub)
			}
			return Result{}
		}
		return m.matchFallback(value)
	}
	return Result{}
}

func (m *Matcher) matchFallback(value string) Result {
	if len(value) > config.FallbackMaxInput {
		return Result{Warning: fmt.Sprintf("regex %q skipped: input of %d bytes exceeds %d", m.fallback.String(), len(value), config.FallbackMaxInput)}
	}
	match, err := m.fallback.FindStringMatch(value)
	if err != nil {
		return Result{Warning: fmt.Sprintf("regex %q: %v", m.fallback.String(), err)}
	}
	if match == nil {
		return Result{}
	}
	groups := match.Groups()
	sub := make([]string, len(groups))
	for i, g := range groups {
		sub[i] = g.String()
	}
	return m.result(value, sub)
}

func (m *Matcher) result(value string, sub []string) Result {
	return Result{OK: true, Version: ExpandVersion(m.version, value, sub), Identifier: ExpandVersion(m.ident, value, sub)}
}

// ExpandVersion replaces $value with the matched value and $1 to $9 with
// regex captures; other text is kept (spec §6.2).
func ExpandVersion(tmpl, value string, sub []string) string {
	if tmpl == "" {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(tmpl); i++ {
		if tmpl[i] != '$' || i+1 >= len(tmpl) {
			b.WriteByte(tmpl[i])
			continue
		}
		if strings.HasPrefix(tmpl[i+1:], "value") {
			b.WriteString(value)
			i += len("value")
			continue
		}
		if n, err := strconv.Atoi(tmpl[i+1 : i+2]); err == nil && n >= 1 {
			if n < len(sub) {
				b.WriteString(sub[n])
			}
			i++
			continue
		}
		b.WriteByte('$')
	}
	return strings.TrimSpace(b.String())
}

// RequiredLiteral returns, in lower case, the longest literal that every
// match of an RE2 pattern contains, or "" when there is none. It is used to
// skip evaluating the regex on values that cannot match.
func RequiredLiteral(pattern string) string {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return ""
	}
	return strings.ToLower(required(re.Simplify()))
}

func required(re *syntax.Regexp) string {
	switch re.Op {
	case syntax.OpLiteral:
		return string(re.Rune)
	case syntax.OpCapture, syntax.OpPlus:
		return required(re.Sub[0])
	case syntax.OpRepeat:
		if re.Min >= 1 {
			return required(re.Sub[0])
		}
	case syntax.OpConcat:
		best := ""
		for _, sub := range re.Sub {
			if s := required(sub); len(s) > len(best) {
				best = s
			}
		}
		return best
	}
	return ""
}

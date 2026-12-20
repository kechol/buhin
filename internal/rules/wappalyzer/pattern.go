// SPDX-License-Identifier: GPL-3.0-only

package wappalyzer

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"

	"github.com/kechol/buhin/internal/rules"
)

// pattern is a Wappalyzer pattern split from its tags.
type pattern struct {
	expr    string
	weight  *float64
	version string // the raw version tag, "" when absent
}

// splitTags separates `\;confidence:N` and `\;version:...` from a pattern.
func splitTags(raw string) (pattern, error) {
	parts := strings.Split(raw, `\;`)
	p := pattern{expr: parts[0]}
	for _, tag := range parts[1:] {
		key, value, _ := strings.Cut(tag, ":")
		switch key {
		case "confidence":
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n < 0 || n > 100 {
				return p, fmt.Errorf("bad confidence %q", value)
			}
			w := float64(n) / 100
			p.weight = &w
		case "version":
			p.version = value
		default:
			return p, fmt.Errorf("unknown tag %q", key)
		}
	}
	return p, nil
}

// jsEscapes are the letters that mean something after a backslash in a
// JavaScript regular expression. Any other escaped letter is the letter
// itself there, but may be special in RE2 (\A, \z, \C, \Q, \p ...).
const jsEscapes = "dDwWsSbBnrtvfcxuk"

// fromJS rewrites JavaScript identity escapes of letters to the letters.
func fromJS(expr string) string {
	var b strings.Builder
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if c == '\\' && i+1 < len(expr) {
			next := expr[i+1]
			if isLetter(next) && !strings.ContainsRune(jsEscapes, rune(next)) {
				b.WriteByte(next)
			} else {
				b.WriteByte(c)
				b.WriteByte(next)
			}
			i++
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// literal returns the text a pattern matches when it has no metacharacters
// once escaped punctuation is unescaped.
func literal(expr string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch {
		case c == '\\':
			if i+1 >= len(expr) {
				return "", false
			}
			next := expr[i+1]
			if isLetter(next) || next >= '0' && next <= '9' {
				return "", false
			}
			b.WriteByte(next)
			i++
		case strings.IndexByte(`.^$*+?()[]{}|`, c) >= 0:
			return "", false
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

// setOperator chooses the operator of spec §6.7: exists for an empty
// pattern, contains for a literal, equals for ^literal$, otherwise regex.
func setOperator(s *rules.Signal, expr string) (downgraded string) {
	if expr == "" {
		s.Exists = true
		return "exists"
	}
	if lit, ok := literal(expr); ok {
		s.Contains = lit
		return "contains"
	}
	if strings.HasPrefix(expr, "^") && strings.HasSuffix(expr, "$") && !strings.HasSuffix(expr, `\$`) {
		if lit, ok := literal(expr[1 : len(expr)-1]); ok {
			s.Equals = &lit
			return "equals"
		}
	}
	s.Regex = expr
	return "regex"
}

var backref = regexp.MustCompile(`\\(\d)`)

// versionTemplate turns \1 into $1.
func versionTemplate(v string) string { return backref.ReplaceAllString(v, `$$$1`) }

var ternary = regexp.MustCompile(`^\\(\d)\?([^:]*):(.*)$`)

// branch is one expansion of a ternary version.
type branch struct {
	suffix  string
	expr    string
	version string
}

// expandTernary expands `\N?a:b` into a pattern where group N took part
// (version a) and one where it did not (version b). A branch that cannot
// match is left out; an error means the expression cannot be split.
func expandTernary(expr, version string) ([]branch, bool, error) {
	m := ternary.FindStringSubmatch(version)
	if m == nil {
		return nil, false, nil
	}
	group, _ := strconv.Atoi(m[1])
	re, err := syntax.Parse(expr, syntax.Perl)
	if err != nil {
		return nil, true, fmt.Errorf("ternary version on a pattern RE2 cannot parse: %v", err)
	}
	var out []branch
	for _, b := range []struct {
		want    bool
		suffix  string
		version string
	}{{true, "-if", m[2]}, {false, "-else", m[3]}} {
		forced, err := force(re, group, b.want)
		if err != nil {
			return nil, true, err
		}
		if forced != nil {
			out = append(out, branch{b.suffix, forced.String(), versionTemplate(b.version)})
		}
	}
	if len(out) == 0 {
		return nil, true, fmt.Errorf("no branch of the ternary version can match")
	}
	if len(out) == 1 {
		out[0].suffix = ""
	}
	return out, true, nil
}

func hasCapture(re *syntax.Regexp, group int) bool {
	if re.Op == syntax.OpCapture && re.Cap == group {
		return true
	}
	for _, s := range re.Sub {
		if hasCapture(s, group) {
			return true
		}
	}
	return false
}

// force returns re restricted to matches where capture group takes part
// (want) or does not; nil when no such match exists.
func force(re *syntax.Regexp, group int, want bool) (*syntax.Regexp, error) {
	if !hasCapture(re, group) {
		return re, nil
	}
	with := func(subs ...*syntax.Regexp) *syntax.Regexp {
		c := *re
		c.Sub = subs
		return &c
	}
	empty := &syntax.Regexp{Op: syntax.OpEmptyMatch}
	switch re.Op {
	case syntax.OpCapture:
		if re.Cap == group {
			if want {
				return re, nil
			}
			return nil, nil
		}
		s, err := force(re.Sub[0], group, want)
		if s == nil || err != nil {
			return nil, err
		}
		return with(s), nil
	case syntax.OpConcat:
		var subs []*syntax.Regexp
		for _, s := range re.Sub {
			f, err := force(s, group, want)
			if f == nil || err != nil {
				return nil, err
			}
			if f.Op != syntax.OpEmptyMatch {
				subs = append(subs, f)
			}
		}
		switch len(subs) {
		case 0:
			return empty, nil
		case 1:
			return subs[0], nil
		}
		return with(subs...), nil
	case syntax.OpAlternate:
		var subs []*syntax.Regexp
		for _, s := range re.Sub {
			if want && !hasCapture(s, group) {
				continue
			}
			f, err := force(s, group, want)
			if err != nil {
				return nil, err
			}
			if f != nil {
				subs = append(subs, f)
			}
		}
		switch len(subs) {
		case 0:
			return nil, nil
		case 1:
			return subs[0], nil
		}
		return with(subs...), nil
	case syntax.OpQuest:
		f, err := force(re.Sub[0], group, want)
		if err != nil {
			return nil, err
		}
		if want {
			return f, nil
		}
		if f == nil {
			return empty, nil
		}
		return with(f), nil
	case syntax.OpStar, syntax.OpPlus, syntax.OpRepeat:
		if want {
			return nil, fmt.Errorf("ternary version on a repeated group")
		}
		f, err := force(re.Sub[0], group, false)
		if err != nil {
			return nil, err
		}
		if f == nil {
			if re.Op == syntax.OpStar || re.Op == syntax.OpRepeat && re.Min == 0 {
				return empty, nil
			}
			return nil, nil
		}
		return with(f), nil
	}
	return nil, fmt.Errorf("ternary version on an unsupported construct")
}

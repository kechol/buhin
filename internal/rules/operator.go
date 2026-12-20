// SPDX-License-Identifier: GPL-3.0-only

package rules

import "strings"

// StringOperator returns the string operator that matches what regex expr
// matches, when there is one: contains for a pattern without metacharacters
// (escaped punctuation counts as literal), equals for such a literal
// wrapped in ^...$.
func StringOperator(expr string) (op, value string, ok bool) {
	if lit, ok := literal(expr); ok {
		return "contains", lit, true
	}
	if strings.HasPrefix(expr, "^") && strings.HasSuffix(expr, "$") && !strings.HasSuffix(expr, `\$`) {
		if lit, ok := literal(expr[1 : len(expr)-1]); ok {
			return "equals", lit, true
		}
	}
	return "", "", false
}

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
			if next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z' || next >= '0' && next <= '9' {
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
	return b.String(), b.Len() > 0
}

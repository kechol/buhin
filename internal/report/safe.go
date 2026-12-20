// SPDX-License-Identifier: GPL-3.0-only

package report

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Safe escapes control characters, invisible format characters and invalid
// UTF-8 in text that pages control, so that a scanned site cannot send
// escape sequences (including 8-bit C1 controls) to the user's terminal or
// reorder what it shows.
func Safe(s string) string {
	if utf8.ValidString(s) && !strings.ContainsFunc(s, unsafeRune) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case unsafeRune(r) && r <= 0xff:
			fmt.Fprintf(&b, `\x%02x`, r)
		case unsafeRune(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

// unsafeRune covers C0 and C1 controls and the format characters that
// change direction or hide text (bidi controls, zero-width characters,
// line and paragraph separators, BOM).
func unsafeRune(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0x2028 || r == 0x2029
}

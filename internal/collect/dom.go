// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"fmt"
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/evidence"
	"golang.org/x/net/html"
)

// DOMEvidence evaluates each (CSS selector, attribute) query of the rules
// against a document and returns one html.dom evidence per matched element
// (spec §5.2). With an attribute, the value is the attribute and elements
// without it are skipped; otherwise the value is the element's text.
func DOMEvidence(doc *html.Node, queries [][2]string, pageURL string, scope evidence.Scope, mode evidence.Mode) (out []evidence.Evidence, warnings []string) {
	present := names(doc)
	for _, q := range queries {
		sel, err := cascadia.Compile(q[0])
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("html.dom selector %q: %v", q[0], err))
			continue
		}
		if !mayMatch(q[0], present) {
			continue
		}
		n := 0
		for _, el := range cascadia.QueryAll(doc, sel) {
			var value string
			ok := true
			if q[1] != "" {
				value, ok = attr(el, q[1])
			} else {
				value = text(el)
			}
			if !ok {
				continue
			}
			if n == config.MaxDOMMatches {
				break
			}
			n++
			out = append(out, evidence.Evidence{In: "html.dom", Select: q[0], Attr: q[1], Value: value, URL: pageURL, Scope: scope, Mode: mode})
		}
	}
	return out, warnings
}

// names returns every tag ("<div"), attribute ("[href"), class (".x") and
// id ("#x") name in the document, tag and attribute names lower-cased.
func names(doc *html.Node) map[string]bool {
	set := map[string]bool{}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			set["<"+strings.ToLower(n.Data)] = true
			for _, a := range n.Attr {
				set["["+strings.ToLower(a.Key)] = true
				switch strings.ToLower(a.Key) {
				case "class":
					for _, c := range strings.Fields(a.Val) {
						set["."+c] = true
					}
				case "id":
					set["#"+a.Val] = true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return set
}

// mayMatch reports whether sel can match given the names in the document.
// In a compound selector chain every compound matches some element, so each
// tag, attribute, class and id it names must occur; a group can match when
// one of its selectors can. Selectors with functional pseudo-classes,
// escapes or namespaces are always evaluated.
func mayMatch(sel string, present map[string]bool) bool {
	if strings.ContainsAny(sel, "(\\|") {
		return true
	}
	need := func(prefix, name string) bool {
		if prefix != "." && prefix != "#" {
			name = strings.ToLower(name)
		}
		return name == "" || present[prefix+name]
	}
	nameEnd := func(i int) int {
		for i < len(sel) && isNameByte(sel[i]) {
			i++
		}
		return i
	}
	ok := true // the current selector of the group can still match
	for i := 0; i < len(sel); {
		switch c := sel[i]; {
		case c == ',':
			if ok {
				return true
			}
			ok = true
			i++
		case c == '[':
			i++
			for i < len(sel) && sel[i] == ' ' {
				i++
			}
			j := nameEnd(i)
			ok = ok && need("[", sel[i:j])
			// Skip the rest of the attribute selector, quoted values included.
			for j < len(sel) && sel[j] != ']' {
				if q := sel[j]; q == '"' || q == '\'' {
					if k := strings.IndexByte(sel[j+1:], q); k >= 0 {
						j += k + 1
					}
				}
				j++
			}
			i = j + 1
		case c == '#' || c == '.':
			j := nameEnd(i + 1)
			ok = ok && need(string(c), sel[i+1:j])
			i = j
		case isNameByte(c) && (i == 0 || strings.IndexByte(" >+~,", sel[i-1]) >= 0):
			j := nameEnd(i)
			ok = ok && need("<", sel[i:j])
			i = j
		default:
			i++
		}
	}
	return ok
}

func isNameByte(c byte) bool {
	return c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func attr(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val, true
		}
	}
	return "", false
}

// text returns the text content of n with runs of white space collapsed.
func text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

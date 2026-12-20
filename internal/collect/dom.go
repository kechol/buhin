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
	for _, q := range queries {
		sel, err := cascadia.Compile(q[0])
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("html.dom selector %q: %v", q[0], err))
			continue
		}
		n := 0
		for _, el := range cascadia.QueryAll(doc, sel) {
			value, ok := text(el), true
			if q[1] != "" {
				value, ok = attr(el, q[1])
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

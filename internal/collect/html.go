// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"bytes"
	"io"
	"net/url"
	"strings"

	"github.com/kechol/buhin/internal/evidence"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// Page is a parsed HTML page and what it references.
type Page struct {
	Doc *html.Node
	// Source is the HTML decoded to UTF-8.
	Source   string
	Evidence []evidence.Evidence
	Scripts  []string
	Styles   []string
	Icons    []string
}

// ParseHTML parses a page body. contentType is the response's Content-Type,
// used to decode the body to UTF-8. URLs are resolved against the page URL
// and <base href>.
func ParseHTML(body []byte, contentType, pageURL, domain string) *Page {
	src := decodeHTML(body, contentType)
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		doc = &html.Node{Type: html.DocumentNode}
	}
	p := &Page{Doc: doc, Source: src}
	base, _ := url.Parse(pageURL)
	if b := findBase(doc); b != "" && base != nil {
		if u, err := base.Parse(b); err == nil {
			base = u
		}
	}
	resolve := func(ref string) string {
		ref = strings.TrimSpace(ref)
		if ref == "" || base == nil {
			return ""
		}
		u, err := base.Parse(ref)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" {
			return ""
		}
		u.Fragment = ""
		return u.String()
	}
	add := func(in, name, value, scopeURL string) {
		p.Evidence = append(p.Evidence, evidence.Evidence{
			In: in, Name: name, Value: value, URL: pageURL, Scope: evidence.ScopeOf(domain, scopeURL), Mode: evidence.Passive,
		})
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "meta":
				name := ""
				for _, k := range []string{"name", "property", "http-equiv"} {
					if v, ok := attr(n, k); ok && v != "" {
						name = strings.ToLower(strings.TrimSpace(v))
						break
					}
				}
				if content, ok := attr(n, "content"); ok && name != "" {
					add("html.meta", name, content, pageURL)
				}
			case "script":
				if src, ok := attr(n, "src"); ok {
					if u := resolve(src); u != "" {
						add("html.script.src", "", u, u)
						p.Scripts = append(p.Scripts, u)
					}
				} else if t := rawText(n); strings.TrimSpace(t) != "" {
					add("html.script.inline", "", t, pageURL)
				}
			case "link":
				rel, _ := attr(n, "rel")
				href, _ := attr(n, "href")
				u := resolve(href)
				if u == "" {
					break
				}
				for _, r := range strings.Fields(strings.ToLower(rel)) {
					switch r {
					case "stylesheet":
						p.Styles = append(p.Styles, u)
					case "icon", "shortcut", "apple-touch-icon":
						p.Icons = append(p.Icons, u)
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if t := visibleText(doc); t != "" {
		add("html.text", "", t, pageURL)
	}
	add("html.raw", "", src, pageURL)
	p.Scripts = dedupe(p.Scripts)
	p.Styles = dedupe(p.Styles)
	p.Icons = dedupe(p.Icons)
	return p
}

func decodeHTML(body []byte, contentType string) string {
	r, err := charset.NewReader(bytes.NewReader(body), contentType)
	if err != nil {
		return string(body)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		return string(body)
	}
	return string(out)
}

func findBase(n *html.Node) string {
	if n.Type == html.ElementNode && n.Data == "base" {
		if v, ok := attr(n, "href"); ok {
			return v
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if v := findBase(c); v != "" {
			return v
		}
	}
	return ""
}

// rawText is the content of a raw-text element such as <script>.
func rawText(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

// visibleText is the text of the document outside script, style,
// template and noscript elements, with runs of white space collapsed.
func visibleText(doc *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "template" || n.Data == "noscript") {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return strings.Join(strings.Fields(b.String()), " ")
}

func dedupe(list []string) []string {
	seen := map[string]bool{}
	out := list[:0]
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

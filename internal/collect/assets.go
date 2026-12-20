// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/evidence"
)

var (
	sourceMapRef = regexp.MustCompile(`(?m)^\s*//[#@]\s*sourceMappingURL=(\S+)\s*$|/\*[#@]\s*sourceMappingURL=(\S+?)\s*\*/`)
	cssVarName   = regexp.MustCompile(`(?:^|[\s{;(,])(--[A-Za-z0-9_-]+)\s*:`)
)

// AssetLimits bounds the asset fetch (spec §4.2). Zero values use the
// initial values.
type AssetLimits struct {
	MaxFiles int
	MaxBytes int
}

// Assets fetches what the page references and robots.txt, and turns them
// into evidence of the assets mode (spec §4.1, §5.2). pageURL is where the
// page was served from; the -H values go only to targetURL's origin, which
// differs from pageURL's after a cross-origin redirect.
func (f *Fetcher) Assets(ctx context.Context, p *Page, pageURL, targetURL, domain string, lim AssetLimits) (out []evidence.Evidence, warnings []string) {
	if lim.MaxFiles == 0 {
		lim.MaxFiles = config.MaxAssetFiles
	}
	if lim.MaxBytes == 0 {
		lim.MaxBytes = config.MaxAssetBytes
	}
	add := func(in, name, path, value, at string) {
		out = append(out, evidence.Evidence{In: in, Name: name, Path: path, Value: value, URL: at, Scope: evidence.ScopeOf(domain, at), Mode: evidence.Assets})
	}
	type asset struct {
		url string
		css bool
	}
	var list []asset
	for _, s := range p.Scripts {
		list = append(list, asset{s, false})
	}
	for _, s := range p.Styles {
		list = append(list, asset{s, true})
	}
	// Same-site assets first; the page order is kept within each group.
	slices.SortStableFunc(list, func(a, b asset) int {
		return boolRank(evidence.ScopeOf(domain, a.url) != evidence.FirstParty) - boolRank(evidence.ScopeOf(domain, b.url) != evidence.FirstParty)
	})
	files, bytes, skipped := 0, 0, 0
	fetch := func(u string) ([]byte, bool) {
		if files >= lim.MaxFiles || bytes >= lim.MaxBytes {
			skipped++
			return nil, false
		}
		files++
		r, err := f.GetFor(ctx, u, targetURL)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("asset %s: %v", u, err))
			return nil, false
		}
		warnings = append(warnings, r.Warnings...)
		if r.StatusCode != http.StatusOK {
			return nil, false
		}
		body := r.Body
		if room := lim.MaxBytes - bytes; len(body) > room {
			body = body[:room]
			warnings = append(warnings, fmt.Sprintf("asset %s truncated: total asset limit of %d bytes reached", u, lim.MaxBytes))
		}
		bytes += len(body)
		return body, true
	}
	for _, a := range list {
		body, ok := fetch(a.url)
		if !ok {
			continue
		}
		if a.css {
			add("css.rule", "", "", string(body), a.url)
			seen := map[string]bool{}
			for _, m := range cssVarName.FindAllStringSubmatch(string(body), -1) {
				if !seen[m[1]] {
					seen[m[1]] = true
					add("css.var", "", "", m[1], a.url)
				}
			}
			continue
		}
		add("asset.bundle", "", "", string(body), a.url)
		if mapURL := sourceMapURL(string(body), a.url); mapURL != "" {
			if data, ok := fetch(mapURL); ok {
				var sm struct {
					Sources []string `json:"sources"`
				}
				if err := json.Unmarshal(data, &sm); err != nil {
					warnings = append(warnings, fmt.Sprintf("source map %s: %v", mapURL, err))
				}
				for _, s := range sm.Sources {
					add("asset.sourcemap", "", "", s, mapURL)
				}
			}
		}
	}
	if skipped > 0 {
		warnings = append(warnings, fmt.Sprintf("%d assets not fetched: limit of %d files or %d bytes reached", skipped, lim.MaxFiles, lim.MaxBytes))
	}
	out = append(out, f.favicon(ctx, p, pageURL, targetURL, domain, &warnings)...)
	if robots := originURL(pageURL, "/robots.txt"); robots != "" {
		if r, err := f.GetFor(ctx, robots, targetURL); err == nil && r.StatusCode == http.StatusOK {
			add("asset.file", "", "/robots.txt", string(r.Body), robots)
		}
	}
	return out, warnings
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// sourceMapURL finds the sourceMappingURL comment of a script. Inline
// (data:) maps are not fetched.
func sourceMapURL(js, assetURL string) string {
	ms := sourceMapRef.FindAllStringSubmatch(js, -1)
	if len(ms) == 0 {
		return ""
	}
	last := ms[len(ms)-1]
	ref := cmpOr(last[1], last[2])
	if strings.HasPrefix(ref, "data:") {
		return ""
	}
	base, err := url.Parse(assetURL)
	if err != nil {
		return ""
	}
	u, err := base.Parse(ref)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// originURL returns path on the origin of pageURL.
func originURL(pageURL, path string) string {
	u, err := url.Parse(pageURL)
	if err != nil || u.Host == "" {
		return ""
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: path}).String()
}

// maxIconLinks bounds the icon links tried after /favicon.ico, so a page
// listing many icons cannot multiply requests.
const maxIconLinks = 3

// favicon tries /favicon.ico, then the page's first icon links, and records
// the hashes of the first image found.
func (f *Fetcher) favicon(ctx context.Context, p *Page, pageURL, targetURL, domain string, warnings *[]string) []evidence.Evidence {
	candidates := []string{originURL(pageURL, "/favicon.ico")}
	candidates = append(candidates, p.Icons[:min(len(p.Icons), maxIconLinks)]...)
	for _, c := range candidates {
		if c == "" {
			continue
		}
		r, err := f.GetFor(ctx, c, targetURL)
		if err != nil {
			*warnings = append(*warnings, fmt.Sprintf("favicon %s: %v", c, err))
			continue
		}
		if r.StatusCode != http.StatusOK || len(r.Body) == 0 || strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "text/html") {
			continue
		}
		sum := md5.Sum(r.Body)
		mk := func(in, value string) evidence.Evidence {
			return evidence.Evidence{In: in, Value: value, URL: c, Scope: evidence.ScopeOf(domain, c), Mode: evidence.Assets}
		}
		return []evidence.Evidence{
			mk("asset.favicon.mmh3", strconv.Itoa(int(FaviconMMH3(r.Body)))),
			mk("asset.favicon.md5", hex.EncodeToString(sum[:])),
		}
	}
	return nil
}

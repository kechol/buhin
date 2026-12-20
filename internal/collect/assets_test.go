// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/evidence"
)

func TestMurmur3Vectors(t *testing.T) {
	for in, want := range map[string]uint32{"": 0, "hello": 0x248bfa47, "The quick brown fox jumps over the lazy dog": 0x2e4ff723} {
		if got := murmur3([]byte(in)); got != want {
			t.Errorf("murmur3(%q) = %#x, want %#x", in, got, want)
		}
	}
}

// testImage's expected hashes were computed with an independent Python
// implementation (base64.encodebytes + MurmurHash3 x86_32).
var testImage = []byte(strings.Repeat(string(func() []byte {
	b := make([]byte, 256)
	for i := range b {
		b[i] = byte(i)
	}
	return b
}()), 3))

func TestFaviconMMH3(t *testing.T) {
	if got := FaviconMMH3(testImage); got != 1836528006 {
		t.Fatalf("FaviconMMH3 = %d", got)
	}
}

func TestAssets(t *testing.T) {
	var fetched []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched = append(fetched, r.URL.Path)
		switch r.URL.Path {
		case "/a.js":
			fmt.Fprint(w, "console.log(1)\n//# sourceMappingURL=a.js.map\n")
		case "/a.js.map":
			fmt.Fprint(w, `{"version":3,"sources":["webpack:///./node_modules/react/index.js"]}`)
		case "/b.js", "/c.js":
			fmt.Fprint(w, "x")
		case "/s.css":
			fmt.Fprint(w, ":root{--chakra-colors-red: #f00; --chakra-space-1:4px} .x{color:var(--chakra-colors-red)}")
		case "/favicon.ico":
			http.NotFound(w, r)
		case "/icon.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(testImage)
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: *\nDisallow: /wp-admin/\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f := NewFetcher(HTTPOptions{Deny: noDeny, RequestsPerSecond: 1000})
	p := &Page{
		Scripts: []string{"https://cdn.other.example/third.js", srv.URL + "/a.js", srv.URL + "/b.js", srv.URL + "/c.js"},
		Styles:  []string{srv.URL + "/s.css"},
		Icons:   []string{srv.URL + "/icon.png"},
	}
	ev, warnings := f.Assets(context.Background(), p, srv.URL+"/", srv.URL+"/", "127.0.0.1", AssetLimits{MaxFiles: 5})
	got := map[string][]string{}
	for _, e := range ev {
		got[e.In] = append(got[e.In], e.Value)
		if e.Mode != evidence.Assets {
			t.Errorf("%s mode %s", e.In, e.Mode)
		}
	}
	if !slices.Equal(got["asset.sourcemap"], []string{"webpack:///./node_modules/react/index.js"}) {
		t.Errorf("sourcemap %v", got["asset.sourcemap"])
	}
	if !slices.Equal(got["css.var"], []string{"--chakra-colors-red", "--chakra-space-1"}) {
		t.Errorf("css.var %v", got["css.var"])
	}
	if !slices.Equal(got["asset.favicon.mmh3"], []string{"1836528006"}) || !slices.Equal(got["asset.favicon.md5"], []string{"e6899eaaf06fd702f3ed3f988eb19362"}) {
		t.Errorf("favicon %v %v", got["asset.favicon.mmh3"], got["asset.favicon.md5"])
	}
	if len(got["asset.file"]) != 1 || !strings.Contains(got["asset.file"][0], "/wp-admin/") {
		t.Errorf("robots %v", got["asset.file"])
	}
	// Five files: a.js, its map, b.js, c.js and the stylesheet. The
	// third-party script sorts last and is over the limit.
	if len(got["asset.bundle"]) != 3 || !slices.Contains(fetched, "/s.css") {
		t.Errorf("bundles %d, fetched %v", len(got["asset.bundle"]), fetched)
	}
	if !strings.Contains(strings.Join(warnings, "\n"), "1 assets not fetched") {
		t.Errorf("warnings %v", warnings)
	}
}

func TestAssetsSendHeadersToTargetOnly(t *testing.T) {
	var leaked, sent string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked += r.Header.Get("X-Api-Key")
	}))
	defer other.Close()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent += r.Header.Get("X-Api-Key")
	}))
	defer target.Close()
	f := NewFetcher(HTTPOptions{Deny: noDeny, Headers: []string{"X-Api-Key: s3cr3t"}, RequestsPerSecond: 1000})
	icons := []string{other.URL + "/1.png", other.URL + "/2.png", other.URL + "/3.png", other.URL + "/4.png", other.URL + "/5.png"}
	p := &Page{Scripts: []string{other.URL + "/x.js", target.URL + "/y.js"}, Icons: icons}
	f.Assets(context.Background(), p, target.URL+"/", target.URL+"/", "127.0.0.1", AssetLimits{})
	if leaked != "" || sent == "" {
		t.Fatalf("leaked %q, sent to target %q", leaked, sent)
	}
	// After a redirect to another origin, that origin's assets get no -H.
	leaked, sent = "", ""
	redirected := &Page{Scripts: []string{other.URL + "/z.js"}}
	f.Assets(context.Background(), redirected, other.URL+"/", target.URL+"/", "127.0.0.1", AssetLimits{})
	if leaked != "" {
		t.Fatalf("leaked %q to the redirect destination", leaked)
	}
}

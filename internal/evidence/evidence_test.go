// SPDX-License-Identifier: GPL-3.0-only

package evidence

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func sample() []Evidence {
	return []Evidence{
		{In: "http.header", Name: "server", Value: "nginx", URL: "https://www.example.com/", Scope: FirstParty, Mode: Passive},
		{In: "html.script.src", Value: "https://widget.chat.example/v2/loader.js", URL: "https://www.example.com/", Scope: ThirdParty, Mode: Passive},
		{In: "http.cookie", Name: "session", Value: "0123456789abcdef0123456789abcdef", URL: "https://www.example.com/", Scope: FirstParty, Mode: Passive},
		{In: "http.header", Name: "authorization", Value: "Bearer secret", URL: "https://www.example.com/", Scope: FirstParty, Mode: Passive},
		{In: "asset.bundle", Value: strings.Repeat("x", 5000), URL: "https://www.example.com/app.js", Scope: FirstParty, Mode: Assets},
		{In: "html.dom", Select: "img[srcset]", Attr: "srcset", Value: "/_next/image?w=1", URL: "https://www.example.com/", Scope: FirstParty, Mode: Passive},
		{In: "http.header", Name: "server", Value: "nginx", URL: "https://www.example.com/", Scope: FirstParty, Mode: Render},
	}
}

func TestFinalizeIsOrderIndependent(t *testing.T) {
	want := Finalize(sample(), NewRedactor(nil))
	for i := range 20 {
		items := sample()
		rand.New(rand.NewPCG(uint64(i), 1)).Shuffle(len(items), func(a, b int) { items[a], items[b] = items[b], items[a] })
		if got := Finalize(items, NewRedactor(nil)); !reflect.DeepEqual(got, want) {
			t.Fatalf("shuffle %d: IDs differ\n got %v\nwant %v", i, got, want)
		}
	}
	if len(want) != 6 {
		t.Fatalf("duplicate not merged: %d items", len(want))
	}
	for _, e := range want {
		if e.In == "http.header" && e.Name == "server" && e.Mode != Passive {
			t.Errorf("duplicate kept mode %s, want the least invasive", e.Mode)
		}
	}
}

func TestRedaction(t *testing.T) {
	r := NewRedactor([]string{"X-Api-Key: s3cr3t-value"})
	cases := map[string]string{
		"key=s3cr3t-value":                           "key=[redacted]",
		"mail admin@example.com now":                 "mail [redacted-email] now",
		"t=eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc": "t=[redacted-jwt]",
		"k=ab12cd34ef56ab12cd34ef56ab12cd34ef56":     "k=[redacted-token]",
		"/static/chunks/main-4f2a.js":                "/static/chunks/main-4f2a.js",
		strings.Repeat("a", 40):                      strings.Repeat("a", 40),
	}
	for in, want := range cases {
		if got := r.Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
	if got := CookieShape("Ab3_"); got != "[redacted len=4 chars=aA0_]" {
		t.Errorf("CookieShape = %q", got)
	}
	headers := map[string]string{
		"Proxy-Authorization": "[redacted]",
		"cookie":              "[redacted]",
		"set-cookie":          "sid=[redacted len=6 chars=a0]; Path=/; HttpOnly",
	}
	for name, want := range headers {
		v := "Basic abc"
		if name == "set-cookie" {
			v = "sid=abc123; Path=/; HttpOnly"
		}
		if got := r.Evidence(Evidence{In: "http.header", Name: name, Value: v}).Value; got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	b := &Bundle{Manifest: Manifest{FinalURL: "https://example.com/?u=admin@example.com", Warnings: []string{"key s3cr3t-value"}},
		HTML: "<a href=mailto:admin@example.com>"}
	r.Bundle(b)
	if strings.Contains(b.Manifest.FinalURL+b.Manifest.Warnings[0]+b.HTML, "admin@example.com") || strings.Contains(b.Manifest.Warnings[0], "s3cr3t") {
		t.Errorf("bundle not redacted: %+v %q", b.Manifest, b.HTML)
	}
}

func TestBundleRoundTripWithoutSecrets(t *testing.T) {
	dir := t.TempDir()
	ev := Finalize(sample(), NewRedactor(nil))
	b := &Bundle{
		Manifest: Manifest{Input: "example.com", Target: "https://example.com/", FinalURL: "https://www.example.com/",
			ScannedAt: time.Date(2026, 12, 16, 0, 25, 0, 0, time.UTC), Flags: []string{}, Version: "dev", Status: "ok", StatusCode: 200},
		Evidence: ev,
		HTML:     "<html><body>hi</body></html>",
	}
	if err := Write(dir, b); err != nil {
		t.Fatal(err)
	}
	if !IsBundle(dir) {
		t.Fatal("IsBundle = false")
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	b.Manifest.Schema = BundleSchema
	b.Manifest.Warnings = []string{}
	b.Manifest.HTML = got.Manifest.HTML
	if !reflect.DeepEqual(got, b) {
		t.Fatalf("round trip differs\n got %+v\nwant %+v", got, b)
	}
	var all strings.Builder
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(p)
			all.Write(data)
		}
		return nil
	})
	for _, secret := range []string{"0123456789abcdef0123456789abcdef", "Bearer secret"} {
		if strings.Contains(all.String(), secret) {
			t.Errorf("bundle contains %q", secret)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "bodies"))
	if len(entries) != 2 {
		t.Errorf("bodies/ has %d files, want the HTML and the long asset", len(entries))
	}
}

func TestBundleRoundTripWithLongFields(t *testing.T) {
	dir := t.TempDir()
	// A page controls meta names and URLs, which stay inline however long.
	long := strings.Repeat("x", 100_000)
	b := &Bundle{
		Manifest: Manifest{Target: "https://example.com/", Status: StatusOK},
		Evidence: []Evidence{
			{ID: "e1", In: "html.meta", Name: long, Value: "1", URL: "https://example.com/", Scope: FirstParty, Mode: Passive},
			{ID: "e2", In: "html.script.src", Value: "https://example.com/a.js", URL: "https://example.com/?q=" + long, Scope: FirstParty, Mode: Passive},
		},
	}
	if err := Write(dir, b); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Evidence) != 2 || got.Evidence[0].Name != long || got.Evidence[1].URL != b.Evidence[1].URL {
		t.Fatalf("long fields not read back: %d records", len(got.Evidence))
	}
}

func TestScopeOf(t *testing.T) {
	d := RegistrableDomain("www.example.co.uk")
	if d != "example.co.uk" {
		t.Fatalf("RegistrableDomain = %q", d)
	}
	if ScopeOf(d, "https://cdn.example.co.uk/a.js") != FirstParty {
		t.Error("same registrable domain is third-party")
	}
	if ScopeOf(d, "https://widget.chat.example/a.js") != ThirdParty {
		t.Error("other domain is first-party")
	}
	if RegistrableDomain("127.0.0.1:8080") != "127.0.0.1" {
		t.Error("IP with port")
	}
}

func TestRedactionLeavesShortHeaderValues(t *testing.T) {
	r := NewRedactor([]string{"Accept-Language: en", "Cookie: lang=ja; session=abcd1234efgh", "Authorization: Bearer tok3n-v4lue"})
	in := "wp-content lang=ja session=abcd1234efgh Bearer tok3n-v4lue https://admin:p@ss@staging.example.com/x"
	want := "wp-content lang=ja session=[redacted] [redacted] https://[redacted]@staging.example.com/x"
	if got := r.Text(in); got != want {
		t.Errorf("Text:\n got %s\nwant %s", got, want)
	}
}

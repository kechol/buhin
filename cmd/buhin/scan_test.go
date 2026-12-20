// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"encoding/json"
	"fmt"
	"github.com/kechol/buhin/internal/collect"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/rules"
	"github.com/kechol/buhin/internal/scan"
)

const testRule = `schema: buhin.rule/v1
id: next-js
name: Next.js
categories: [javascript-framework]
detect:
  any:
    - id: next-data
      in: html.dom
      select: 'script#__NEXT_DATA__'
      exists: true
    - id: static-path
      in: html.script.src
      contains: '/_next/static/'
    - id: powered-by
      in: http.header
      name: x-powered-by
      regex: '^Next\.js(?: (\d[\d.]*))?'
      version: '$1'
    - id: global
      in: js.global
      path: next.version
      regex: '^(\d[\d.]*)$'
      version: '$1'
provenance:
  origin: own
  license: GPL-3.0
`

// useTestRules makes scans judge with testRule.
func useTestRules(t *testing.T) { useRules(t, testRule) }

// useRules makes scan load the given rule documents.
func useRules(t *testing.T, docs ...string) {
	t.Helper()
	var rs []*rules.Rule
	for _, d := range docs {
		r, err := rules.ParseYAML("test.yaml", []byte(d))
		if err != nil {
			t.Fatal(err)
		}
		rs = append(rs, r)
	}
	saved := loadRules
	loadRules = func() (*scan.Rules, error) {
		return &scan.Rules{Engine: detect.NewEngine(rs), Version: "test"}, nil
	}
	t.Cleanup(func() { loadRules = saved })
}

func testSite(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("X-Powered-By", "Next.js 14.2.5")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "abcDEF123"})
			fmt.Fprint(w, `<html><head><script src="/_next/static/chunks/main.js"></script></head>`+
				`<body><h1>Hi</h1><script id="__NEXT_DATA__" type="application/json">{}</script></body></html>`)
		case "/_next/static/chunks/main.js":
			fmt.Fprint(w, "console.log(1)")
		case "/blocked":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `<html><head><title>Just a moment...</title></head><body><div class="cf-turnstile"></div></body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func decodeLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var list []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		list = append(list, m)
	}
	return list
}

func TestScanJSONEndToEnd(t *testing.T) {
	useTestRules(t)
	srv := testSite(t)
	code, out, stderr := runCLI(t, "", srv.URL, "--json", "--allow-private")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	res := decodeLines(t, out)
	if len(res) != 1 || res[0]["status"] != "ok" || res[0]["rules"] != "test" {
		t.Fatalf("result %v", res)
	}
	techs := res[0]["technologies"].([]any)
	if len(techs) != 1 {
		t.Fatalf("technologies %v", techs)
	}
	next := techs[0].(map[string]any)
	if next["id"] != "next-js" || next["version"] != "14.2.5" || len(next["evidence"].([]any)) != 3 {
		t.Fatalf("next-js %v", next)
	}
	if strings.Contains(out, "abcDEF123") {
		t.Fatal("cookie value not redacted")
	}
}

func TestScanSavedBundleGivesSameResult(t *testing.T) {
	useTestRules(t)
	srv := testSite(t)
	dir := filepath.Join(t.TempDir(), "bundle")
	code, live, stderr := runCLI(t, "", srv.URL, "--json", "--allow-private", "--save", dir)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	code, again, stderr := runCLI(t, "", "scan", dir, "--json")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	a, b := decodeLines(t, live)[0], decodeLines(t, again)[0]
	for _, k := range []string{"input", "scanned_at"} {
		delete(a, k)
		delete(b, k)
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Fatalf("results differ:\nlive  %s\nagain %s", ja, jb)
	}
}

func TestScanPartialFailure(t *testing.T) {
	useTestRules(t)
	srv := testSite(t)
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	code, out, _ := runCLI(t, "", closed.URL, srv.URL, srv.URL+"/blocked", "--json", "--allow-private")
	if code != exitPartial {
		t.Fatalf("exit %d", code)
	}
	res := decodeLines(t, out)
	if len(res) != 3 {
		t.Fatalf("%d results", len(res))
	}
	if res[0]["status"] != "error" || res[0]["error"] == "" || res[1]["status"] != "ok" || res[2]["status"] != "blocked" {
		t.Fatalf("statuses %v / %v / %v", res[0]["status"], res[1]["status"], res[2]["status"])
	}
}

func TestScanRefusesLoopbackByDefault(t *testing.T) {
	useTestRules(t)
	srv := testSite(t)
	code, out, _ := runCLI(t, "", srv.URL, "--json")
	if code != exitPartial || !strings.Contains(out, "destination refused") {
		t.Fatalf("exit %d: %s", code, out)
	}
}

func TestScanText(t *testing.T) {
	useTestRules(t)
	srv := testSite(t)
	code, out, _ := runCLI(t, "", srv.URL, "--allow-private")
	if code != exitOK || !strings.Contains(out, "Next.js 14.2.5") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestScanRedactsURLCredentials(t *testing.T) {
	useTestRules(t)
	srv := testSite(t)
	withCreds := strings.Replace(srv.URL, "http://", "http://admin:hunter2@", 1)
	dir := filepath.Join(t.TempDir(), "bundle")
	_, out, stderr := runCLI(t, "", withCreds, "--json", "--allow-private", "--save", dir)
	saved, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	ev, _ := os.ReadFile(filepath.Join(dir, "evidence.jsonl"))
	for name, s := range map[string]string{"output": out, "stderr": stderr, "manifest": string(saved), "evidence": string(ev)} {
		if strings.Contains(s, "hunter2") {
			t.Errorf("%s contains the URL password:\n%s", name, s)
		}
	}
}

func TestScanRender(t *testing.T) {
	if _, ok := collect.BrowserPath(); !ok {
		t.Skip("no Chrome or Chromium installed")
	}
	useTestRules(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><body><script>fetch('/api/v1/items'); window.next = {version: '14.2.5'}</script></body></html>`)
		}
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "bundle")
	code, out, stderr := runCLI(t, "", srv.URL, "--render", "--json", "--allow-private", "--save", dir)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, `"flags":["render"]`) || !strings.Contains(out, srv.URL+"/api/v1/items") {
		t.Fatalf("render evidence missing: %s", out)
	}
	if !strings.Contains(out, `"id":"next-js"`) || !strings.Contains(out, `"version":"14.2.5"`) {
		t.Fatalf("js.global version not detected: %s", out)
	}
	m, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if !strings.Contains(string(m), `"rendered_html"`) {
		t.Fatalf("rendered HTML not saved: %s", m)
	}
	_, again, _ := runCLI(t, "", dir, "--render", "--json")
	if !strings.Contains(again, "--render is ignored when judging a bundle") {
		t.Fatalf("no warning for --render on a bundle: %s", again)
	}
}

func TestScanRenderedDOM(t *testing.T) {
	if _, ok := collect.BrowserPath(); !ok {
		t.Skip("no Chrome or Chromium installed")
	}
	useTestRules(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><body><script>
const s = document.createElement('script'); s.id = '__NEXT_DATA__'; s.type = 'application/json'; s.textContent = '{}';
document.body.appendChild(s);
</script></body></html>`)
	}))
	defer srv.Close()
	_, plain, _ := runCLI(t, "", srv.URL, "--json", "--allow-private")
	if strings.Contains(plain, `"id":"next-js"`) {
		t.Fatalf("client-side element matched without --render: %s", plain)
	}
	dir := filepath.Join(t.TempDir(), "bundle")
	code, rendered, stderr := runCLI(t, "", srv.URL, "--render", "--json", "--allow-private", "--save", dir)
	if code != exitOK || !strings.Contains(rendered, `"id":"next-js"`) {
		t.Fatalf("client-side element not matched with --render (exit %d): %s %s", code, rendered, stderr)
	}
	_, again, _ := runCLI(t, "", dir, "--json")
	detections := func(out string) string {
		var r struct {
			Detections json.RawMessage `json:"detections"`
		}
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(r.Detections)
	}
	if detections(again) != detections(rendered) {
		t.Fatalf("judged again from the bundle:\n%s\nwant\n%s", detections(again), detections(rendered))
	}
}

func TestScanIdentifiersWithThePack(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><head><script async src="https://www.googletagmanager.com/gtm.js?id=GTM-TEST123"></script></head>
<body><noscript><iframe src="https://www.googletagmanager.com/ns.html?id=GTM-TEST123" height="0" width="0"></iframe></noscript></body></html>`)
	}))
	defer srv.Close()
	_, out, stderr := runCLI(t, "", srv.URL, "--json", "--allow-private")
	var r struct {
		Identifiers []struct {
			Type, Value string
			Evidence    []string
		} `json:"identifiers"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v: %s %s", err, out, stderr)
	}
	if len(r.Identifiers) != 1 || r.Identifiers[0].Type != "gtm" || r.Identifiers[0].Value != "GTM-TEST123" || len(r.Identifiers[0].Evidence) != 2 {
		t.Fatalf("identifiers = %+v", r.Identifiers)
	}
	_, text, _ := runCLI(t, "", srv.URL, "--allow-private")
	if !strings.Contains(text, "\nidentifiers\n  gtm GTM-TEST123\n") {
		t.Fatalf("text output lacks the identifier:\n%s", text)
	}
}

func TestScanWithEmbeddedPackOnly(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	srv := testSite(t)
	code, out, stderr := runCLI(t, "", srv.URL, "--json", "--allow-private")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, `"id":"next-js"`) {
		t.Fatalf("Next.js not detected with the embedded pack: %s", out)
	}
}

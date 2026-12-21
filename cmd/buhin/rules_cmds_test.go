// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/scan"
	rulepack "github.com/kechol/buhin/rules"
)

func TestRulesUpdate(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	sum := fmt.Sprintf("%x  pack.json.gz\n", sha256.Sum256(rulepack.Pack))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good/pack.json.gz", "/bad/pack.json.gz":
			w.Write(rulepack.Pack)
		case "/good/pack.json.gz.sha256":
			fmt.Fprint(w, sum)
		case "/bad/pack.json.gz.sha256":
			fmt.Fprint(w, strings.Repeat("0", 64))
		}
	}))
	defer srv.Close()
	saved := packURL
	t.Cleanup(func() { packURL = saved })

	packURL = srv.URL + "/bad/pack.json.gz"
	code, _, stderr := runCLI(t, "", "rules", "update")
	if code == exitOK || !strings.Contains(stderr, "checksum mismatch") {
		t.Fatalf("bad checksum: exit %d %s", code, stderr)
	}
	if _, err := os.Stat(scan.PackPath()); err == nil {
		t.Fatal("a pack with a bad checksum was installed")
	}
	packURL = srv.URL + "/good/pack.json.gz"
	code, out, stderr := runCLI(t, "", "rules", "update")
	if code != exitOK || !strings.Contains(out, "installed rule pack") {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	if got, _ := os.ReadFile(scan.PackPath()); string(got) != string(rulepack.Pack) {
		t.Fatal("installed pack differs")
	}
}

const checkRule = `# A rule written by hand.
schema: buhin.rule/v1
id: acme
name: Acme
categories: [cms]
provenance: {origin: user, license: MIT}
detect:
  any:
    - {id: gen, in: html.meta, name: generator, regex: '^Acme ([\d.]+)', version: '$1'}   # the generator tag
    - {id: lit, in: html.raw, regex: 'acme-widget'}
tests:
  - {bundle: bundles/acme, expect: {detected: true, version: '%s'}}
`

func writeCheckFixture(t *testing.T, version string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "acme.yaml"), []byte(fmt.Sprintf(checkRule, version)), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &evidence.Bundle{
		Manifest: evidence.Manifest{Schema: evidence.BundleSchema, Input: "https://example.com/", Target: "https://example.com/", ScannedAt: time.Now(), Status: "ok"},
		Evidence: evidence.Finalize([]evidence.Evidence{{In: "html.meta", Name: "generator", Value: "Acme 2.1", URL: "https://example.com/", Scope: evidence.FirstParty, Mode: evidence.Passive}}, nil),
	}
	if err := evidence.Write(filepath.Join(dir, "bundles", "acme"), b); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRulesCheck(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := writeCheckFixture(t, "2.1")
	file := filepath.Join(dir, "acme.yaml")

	code, out, stderr := runCLI(t, "", "rules", "check", "--no-fix", dir)
	if code == exitOK || !strings.Contains(stderr, "not in canonical form") {
		t.Fatalf("--no-fix on a non-canonical file: exit %d %s", code, stderr)
	}
	code, out, stderr = runCLI(t, "", "rules", "check", dir)
	if code != exitOK || !strings.Contains(out, "formatted") || !strings.Contains(out, "1 tests (0 failed)") {
		t.Fatalf("exit %d:\n%s\n%s", code, out, stderr)
	}
	if !strings.Contains(stderr, `signal lit: regex "acme-widget" can be contains`) {
		t.Errorf("no string-operator warning: %s", stderr)
	}
	first, _ := os.ReadFile(file)
	if !strings.Contains(string(first), "# A rule written by hand.") || !strings.Contains(string(first), "# the generator tag") {
		t.Errorf("comments lost:\n%s", first)
	}
	code, out, _ = runCLI(t, "", "rules", "check", "--no-fix", dir)
	second, _ := os.ReadFile(file)
	if code != exitOK || strings.Contains(out, "formatted") || string(first) != string(second) {
		t.Fatalf("second run changed the file or failed: exit %d %s", code, out)
	}

	failing := writeCheckFixture(t, "9.9")
	code, out, stderr = runCLI(t, "", "rules", "check", failing)
	if code != exitPartial || !strings.Contains(stderr, `version = "2.1", want "9.9"`) || !strings.Contains(out, "(1 failed)") {
		t.Fatalf("failing test: exit %d %s %s", code, out, stderr)
	}
}

func TestRulesCheckReadsUserRulesAsScansDo(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	dir := filepath.Join(cfg, "buhin", "rules")
	rule := "schema: buhin.rule/v1\nid: %s\nname: Acme\ncategories: [cms]\ndetect:\n  any:\n    - {id: h, in: http.header, name: x-acme, exists: true}\nprovenance: {origin: user, license: GPL-3.0-only}\n"
	for _, p := range []string{"acme.yaml", "sub/nested.yaml", "proposed/draft.yaml"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		id := strings.TrimSuffix(filepath.Base(p), ".yaml")
		os.WriteFile(filepath.Join(dir, p), []byte(fmt.Sprintf(rule, id)), 0o644)
	}
	code, out, stderr := runCLI(t, "", "rules", "check")
	if code != exitOK || !strings.Contains(out, "checked 1 files") {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
}

func TestRulesShow(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	os.MkdirAll(filepath.Join(cfg, "buhin", "rules"), 0o755)
	os.WriteFile(filepath.Join(cfg, "buhin", "rules", "wordpress.yaml"), []byte("schema: buhin.rule/v1\nid: wordpress\npatch:\n  set:\n    name: WordPress (patched)\n"), 0o644)
	code, out, _ := runCLI(t, "", "rules", "show", "wordpress")
	if code != exitOK || !strings.Contains(out, "# pack ") || !strings.Contains(out, "# user patch: ") || !strings.Contains(out, "name: WordPress (patched)") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if code, _, _ := runCLI(t, "", "rules", "show", "no-such-technology"); code != exitPartial {
		t.Fatalf("missing rule: exit %d", code)
	}
	os.WriteFile(filepath.Join(cfg, "buhin", "rules", "acme.yaml"), []byte("schema: buhin.rule/v1\nid: acme\nname: Acme\ncategories: [cms]\ndetect:\n  any:\n    - {id: h, in: http.header, name: x-acme, exists: true}\nprovenance: {origin: user, license: GPL-3.0-only}\n"), 0o644)
	code, out, _ = runCLI(t, "", "rules", "show", "acme")
	if code != exitOK || !strings.Contains(out, "# user rule: ") || strings.Contains(out, "replaces") || strings.Contains(out, "# pack ") {
		t.Fatalf("new user rule: exit %d:\n%s", code, out)
	}
}

func TestRulesCheckRepositoryPatches(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	files := map[string]string{
		"categories.yaml":    "schema: buhin.categories/v1\ncategories:\n  cms: {name: CMS}\n",
		"imported/acme.yaml": "schema: buhin.rule/v1\nid: acme\nname: Acme\ncategories: [cms]\ndetect:\n  any:\n    - {id: html-0, in: html.raw, contains: 'acme'}\nprovenance: {origin: imported, license: GPL-3.0}\n",
		"patches/acme.yaml":  "schema: buhin.rule/v1\nid: acme\npatch:\n  disable: [html-0]\n  add:\n    - {id: own, in: html.raw, contains: 'acme-widget'}\n",
	}
	for name, content := range files {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}
	code, out, stderr := runCLI(t, "", "rules", "check", filepath.Join(root, "patches"))
	if code != exitOK || !strings.Contains(out, "0 errors") {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	os.WriteFile(filepath.Join(root, "patches", "acme.yaml"), []byte("schema: buhin.rule/v1\nid: acme\npatch:\n  disable: [html-9]\n"), 0o644)
	if code, _, stderr := runCLI(t, "", "rules", "check", filepath.Join(root, "patches")); code != exitPartial || !strings.Contains(stderr, `no signal "html-9"`) {
		t.Fatalf("bad patch: exit %d %s", code, stderr)
	}
}

func TestRulesCheckOwnRequiresRE2(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "categories.yaml"), []byte("schema: buhin.categories/v1\ncategories:\n  cms: {name: CMS}\n"), 0o644)
	os.MkdirAll(filepath.Join(root, "own"), 0o755)
	file := filepath.Join(root, "own", "acme.yaml")
	os.WriteFile(file, []byte("schema: buhin.rule/v1\nid: acme\nname: Acme\ncategories: [cms]\ndetect:\n  any:\n    - {id: html, in: html.raw, regex: 'acme(?=-widget)'}\nprovenance: {origin: own, license: GPL-3.0-only}\n"), 0o644)
	code, _, stderr := runCLI(t, "", "rules", "check", "--no-fix", file)
	if code != exitPartial || !strings.Contains(stderr, "must compile with RE2") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

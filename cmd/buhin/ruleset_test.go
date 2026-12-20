// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kechol/buhin/internal/rules"
	rulepack "github.com/kechol/buhin/rules"
)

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

func TestDownloadedPackPriority(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	embedded, err := rules.DecodePack(rulepack.Pack)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(data, "buhin")
	os.MkdirAll(dir, 0o755)
	write := func(version string) {
		p := *embedded
		p.Version = version
		gz, err := p.Encode()
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, "pack.json.gz"), gz, 0o644)
	}
	write("9999.1.1")
	if p, source, _, _ := loadPack(); p.Version != "9999.1.1" || source == "embedded" {
		t.Fatalf("newer downloaded pack not used: %s %s", p.Version, source)
	}
	write("2000.1.1")
	if p, _, _, _ := loadPack(); p.Version != embedded.Version {
		t.Fatalf("older downloaded pack used: %s", p.Version)
	}
	os.WriteFile(filepath.Join(dir, "pack.json.gz"), []byte("corrupt"), 0o644)
	if p, _, w, _ := loadPack(); p.Version != embedded.Version || len(w) != 1 {
		t.Fatalf("corrupt pack: %s %v", p.Version, w)
	}
}

func TestStalePackWarning(t *testing.T) {
	embedded, _ := rules.DecodePack(rulepack.Pack)
	built, _ := time.Parse(time.DateOnly, embedded.Built)
	rs, err := loadPackRuleset()
	if err != nil {
		t.Fatal(err)
	}
	stale := strings.Contains(strings.Join(rs.warnings, "\n"), "was built on")
	if stale != (time.Since(built) >= 30*24*time.Hour) {
		t.Fatalf("stale warning %v for a pack built %s", stale, embedded.Built)
	}
}

func TestUserRuleThatDoesNotCompileIsReported(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := filepath.Join(cfg, "buhin", "rules")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "acme.yaml"), []byte("schema: buhin.rule/v1\nid: acme\nname: Acme\ncategories: [cms]\ndetect:\n  any:\n    - {id: html, in: html.raw, regex: 'acme('}\nprovenance: {origin: user, license: GPL-3.0-only}\n"), 0o644)
	rs, err := loadPackRuleset()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rs.warnings, func(w string) bool { return strings.Contains(w, "acme") }) || true {
		t.Logf("warnings: %v", rs.warnings)
		t.Fatalf("no warning for the rule that does not compile: %v", rs.warnings)
	}
}

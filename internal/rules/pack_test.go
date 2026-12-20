// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const packCats = "schema: buhin.categories/v1\ncategories:\n  cms: {name: CMS}\n"

func TestBuildPack(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"categories.yaml":         packCats,
		"imported/wordpress.yaml": baseWordPress + "meta: {website: https://wordpress.org}\n",
		"own/ghost.yaml": `schema: buhin.rule/v1
id: ghost
name: Ghost
categories: [cms]
detect:
  any:
    - {id: gen, in: html.meta, name: generator, regex: '^Ghost ([\d.]+)', version: '$1'}
provenance: {origin: own, license: MIT}
`,
		"patches/wordpress.yaml": "schema: buhin.rule/v1\nid: wordpress\npatch:\n  disable: [html-3]\n",
	})
	p, err := BuildPack(dir, "2026.12.1", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Rules) != 2 || p.Licenses["GPL-3.0"] != 1 || p.Licenses["MIT"] != 1 || p.Meta["wordpress"].Website == "" || p.Rules[1].Meta != nil {
		t.Fatalf("pack %+v", p)
	}
	if len(p.Rules[1].Detect.Any) != 1 {
		t.Fatal("patch not applied")
	}
	gz, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodePack(gz)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "2026.12.1" || got.Built != "2026-12-01" || got.Rules[1].Meta.Website != "https://wordpress.org" {
		t.Fatalf("decoded %+v", got)
	}

	// A changed byte makes the checksum fail.
	zr, _ := gzip.NewReader(bytes.NewReader(gz))
	raw, _ := io.ReadAll(zr)
	tampered := bytes.Replace(raw, []byte("Ghost"), []byte("Ghast"), 1)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(tampered)
	zw.Close()
	if _, err := DecodePack(buf.Bytes()); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("tampered pack: %v", err)
	}
}

func TestBuildPackRejects(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"fallback regex in own": {"own/x.yaml": "schema: buhin.rule/v1\nid: x\nname: X\ncategories: [cms]\ndetect:\n  any:\n    - {id: a, in: html.raw, regex: '(?<=a)b'}\nprovenance: {origin: own, license: MIT}\n"},
		"orphan patch":          {"patches/y.yaml": "schema: buhin.rule/v1\nid: y\npatch:\n  disable: [a]\n"},
	} {
		dir := t.TempDir()
		files["categories.yaml"] = packCats
		writeFiles(t, dir, files)
		if _, err := BuildPack(dir, "1", time.Now()); err == nil {
			t.Errorf("%s: built", name)
		}
	}
	if !Newer("2026.12.21", "2026.12.3") || Newer("2026.1.1", "2026.1.1") || Newer("bad", "2026.1.1") || !Newer("2026.1.1", "bad") {
		t.Fatal("Newer")
	}
}

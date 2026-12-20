// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

const probeRules = `schema: buhin.rule/v1
id: acme-cms
name: Acme CMS
categories: [cms]
detect:
  any:
    - {id: script, in: html.script.src, contains: '/acme/static/'}
    - {id: probe, in: probe.body, path: /acme/version, regex: '^Acme (\d[\d.]*)', version: '$1'}
provenance: {origin: own, license: GPL-3.0}
---
schema: buhin.rule/v1
id: other-cms
name: Other CMS
categories: [cms]
detect:
  any:
    - {id: header, in: http.header, name: x-other, exists: true}
    - {id: probe, in: probe.body, path: /other/version, exists: true}
provenance: {origin: own, license: GPL-3.0}
`

func TestScanActive(t *testing.T) {
	useRules(t, strings.Split(probeRules, "---\n")...)
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<html><head><script src="/acme/static/app.js"></script></head></html>`)
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: *\nDisallow: /private\n")
		case "/acme/version":
			fmt.Fprint(w, "Acme 5.1.0")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	code, out, stderr := runCLI(t, "", srv.URL, "--active", "-v", "--json", "--allow-private")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "warning: --active requests paths") {
		t.Errorf("no notice off a terminal: %s", stderr)
	}
	if !strings.Contains(stderr, "active: GET "+srv.URL+"/acme/version: 200") || !strings.Contains(stderr, "active: GET "+srv.URL+"/buhin-") {
		t.Errorf("-v does not list the requests sent: %s", stderr)
	}
	mu.Lock()
	if slices.Contains(paths, "/other/version") {
		t.Errorf("probe sent for a technology the first pass did not match: %v", paths)
	}
	mu.Unlock()
	if !strings.Contains(out, `"version":"5.1.0"`) || !strings.Contains(out, `"flags":["active"]`) {
		t.Errorf("probe evidence not judged: %s", out)
	}
}

func TestConfirmActive(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var errw bytes.Buffer
	err := confirmActive(strings.NewReader("n\n"), &errw, true)
	var ee *exitError
	if !errors.As(err, &ee) || ee.code != exitUsage {
		t.Fatalf("declined: %v", err)
	}
	if err := confirmActive(strings.NewReader("y\n"), &errw, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "buhin", activeConsentFile)); err != nil {
		t.Fatalf("consent not recorded: %v", err)
	}
	errw.Reset()
	if err := confirmActive(strings.NewReader(""), &errw, true); err != nil || errw.Len() != 0 {
		t.Fatalf("asked again after consent: %v %q", err, errw.String())
	}
}

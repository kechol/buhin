// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Golden tests judge the bundles in testdata/golden/<site>/bundle and
// compare the result with expected.json (spec §11.4).
//
//	go test ./cmd/buhin -run Golden -update      rewrite expected.json
//	go test ./cmd/buhin -run Golden -regenerate  collect the bundles again
//	                                              from testdata/sites, then
//	                                              rewrite expected.json
//	    -site <name>                              only that site's bundle
//
// A site whose site.json lists flags (such as --render) is scanned with
// them; regenerating it needs what they need, such as a browser.
var (
	update     = flag.Bool("update", false, "rewrite the expected results of golden tests and docs/cli.md")
	regenerate = flag.Bool("regenerate", false, "collect the golden bundles again from testdata/sites")
	onlySite   = flag.String("site", "", "with -regenerate, collect only this site")
)

const (
	sitesDir  = "../../testdata/sites"
	goldenDir = "../../testdata/golden"
)

type siteConfig struct {
	Flags   []string                  `json:"flags"`
	Headers map[string]map[string]any `json:"headers"`
	Status  map[string]int            `json:"status"`
}

func readSiteConfig(t *testing.T, dir string) siteConfig {
	data, err := os.ReadFile(filepath.Join(dir, "site.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg siteConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// siteHandler serves testdata/sites/<name>/files with the headers and
// statuses of site.json. No Date header is sent so bundles stay stable.
func siteHandler(cfg siteConfig, dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Date"] = nil
		p := r.URL.Path
		file := p
		if strings.HasSuffix(file, "/") {
			file += "index.html"
		}
		body, err := os.ReadFile(filepath.Join(dir, "files", filepath.FromSlash(path.Clean(file))))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if ct := mime.TypeByExtension(path.Ext(file)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		for name, v := range cfg.Headers[p] {
			switch v := v.(type) {
			case string:
				w.Header().Add(name, v)
			case []any:
				for _, x := range v {
					w.Header().Add(name, x.(string))
				}
			}
		}
		if code := cfg.Status[p]; code != 0 {
			w.WriteHeader(code)
		}
		w.Write(body)
	})
}

// offline resolves nothing, so third-party URLs on the sites are recorded
// but never fetched.
type offline struct{}

func (offline) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	return nil, errors.New("network disabled for golden sites")
}

func regenerateBundles(t *testing.T) {
	sites, err := os.ReadDir(sitesDir)
	if err != nil {
		t.Fatal(err)
	}
	saved := hostResolver
	hostResolver = offline{}
	defer func() { hostResolver = saved }()
	for _, s := range sites {
		if *onlySite != "" && s.Name() != *onlySite {
			continue
		}
		site := filepath.Join(sitesDir, s.Name())
		cfg := readSiteConfig(t, site)
		srv := httptest.NewServer(siteHandler(cfg, site))
		dir := filepath.Join(goldenDir, s.Name(), "bundle")
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		args := slices.Concat([]string{srv.URL + "/", "--allow-private", "--json", "--save", dir}, cfg.Flags)
		if code, _, stderr := runCLI(t, "", args...); code == exitUsage {
			t.Fatalf("%s: %s", s.Name(), stderr)
		}
		srv.Close()
	}
}

func TestGolden(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if *regenerate {
		regenerateBundles(t)
	}
	sites, err := os.ReadDir(goldenDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) == 0 {
		t.Fatal("no golden bundles")
	}
	for _, s := range sites {
		t.Run(s.Name(), func(t *testing.T) {
			dir := filepath.Join(goldenDir, s.Name())
			_, out, stderr := runCLI(t, "", "scan", filepath.Join(dir, "bundle"), "--json")
			var res map[string]any
			if err := json.Unmarshal([]byte(out), &res); err != nil {
				t.Fatalf("%v: %s", err, stderr)
			}
			// The pack version changes with every rebuild; the detections
			// are what the golden files pin down.
			res["rules"] = "<pack>"
			got, _ := json.MarshalIndent(res, "", "  ")
			got = append(got, '\n')
			expected := filepath.Join(dir, "expected.json")
			if *update || *regenerate {
				if err := os.WriteFile(expected, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(expected)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("result differs from %s (run go test ./cmd/buhin -run Golden -update and review the diff):\n%s", expected, got)
			}
		})
	}
}

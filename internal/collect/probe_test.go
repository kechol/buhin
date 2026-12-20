// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kechol/buhin/internal/evidence"
)

func probeSite(t *testing.T, robots func(w http.ResponseWriter)) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch {
		case r.URL.Path == "/robots.txt":
			robots(w)
		case r.URL.Path == "/magento_version":
			w.Header().Set("X-Probe", "yes")
			fmt.Fprint(w, "Magento/2.4")
		default:
			http.Error(w, "Whitelabel Error Page", http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(paths)
	}
}

func TestProbe(t *testing.T) {
	srv, requested := probeSite(t, func(w http.ResponseWriter) {})
	robots := "User-agent: *\nDisallow: /private\n"
	f := NewFetcher(HTTPOptions{Deny: noDeny})
	ev, sent, warnings := Probe(context.Background(), f, srv.URL+"/", srv.URL+"/", &robots, []string{"/magento_version", "/missing", "/private/x"})
	if len(warnings) != 0 {
		t.Fatal(warnings)
	}
	got := requested()
	if slices.Contains(got, "/private/x") || !slices.Contains(got, "/magento_version") || !slices.Contains(got, "/missing") {
		t.Fatalf("requested %v", got)
	}
	errorPath := got[len(got)-1]
	if !strings.HasPrefix(errorPath, "/buhin-") {
		t.Fatalf("no error-page request: %v", got)
	}
	has := func(in, name, path, value string) bool {
		return slices.ContainsFunc(ev, func(e evidence.Evidence) bool {
			return e.In == in && e.Name == name && e.Path == path && strings.Contains(e.Value, value) && e.Mode == evidence.Active
		})
	}
	if !has("probe.body", "", "/magento_version", "Magento/2.4") || !has("probe.header", "x-probe", "/magento_version", "yes") {
		t.Errorf("rule probe evidence missing: %v", ev)
	}
	if !has("probe.body", "", errorPath, "Whitelabel Error Page") {
		t.Errorf("error page evidence missing: %v", ev)
	}
	if slices.ContainsFunc(ev, func(e evidence.Evidence) bool { return e.Path == "/missing" }) {
		t.Errorf("a 404 rule probe became evidence: %v", ev)
	}
	if len(sent) != 4 || !strings.Contains(sent[2], "skipped") || !strings.Contains(sent[2], "/private/x") {
		t.Errorf("sent = %q", sent)
	}
}

func TestProbeRobotsUnreachable(t *testing.T) {
	srv, requested := probeSite(t, func(w http.ResponseWriter) { w.WriteHeader(http.StatusServiceUnavailable) })
	f := NewFetcher(HTTPOptions{Deny: noDeny})
	ev, _, warnings := Probe(context.Background(), f, srv.URL+"/", srv.URL+"/", nil, []string{"/magento_version"})
	if len(ev) != 0 || !slices.Equal(requested(), []string{"/robots.txt"}) || len(warnings) != 1 {
		t.Fatalf("with robots.txt unreachable: requested %v, evidence %v, warnings %v", requested(), ev, warnings)
	}
}

func TestProbeRobotsRefetched(t *testing.T) {
	srv, requested := probeSite(t, func(w http.ResponseWriter) { fmt.Fprint(w, "User-agent: buhin\nDisallow: /magento\n") })
	f := NewFetcher(HTTPOptions{Deny: noDeny})
	Probe(context.Background(), f, srv.URL+"/", srv.URL+"/", nil, []string{"/magento_version"})
	if got := requested(); len(got) != 2 || got[0] != "/robots.txt" || !strings.HasPrefix(got[1], "/buhin-") {
		t.Fatalf("requested %v", got)
	}
}

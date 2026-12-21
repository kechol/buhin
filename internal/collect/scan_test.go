// SPDX-License-Identifier: GPL-3.0-only

package collect

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/evidence"
)

// Some bot protection rejects a client by resetting the HTTP/2 stream of
// its first request instead of serving a challenge (spec §4.3).
func TestCollectStreamResetIsBlocked(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/reset", http.StatusFound)
			return
		}
		// The HTTP/2 server answers an aborted handler with RST_STREAM.
		panic(http.ErrAbortHandler)
	}))
	srv.EnableHTTP2 = true
	srv.Config.ErrorLog = nil
	srv.StartTLS()
	defer srv.Close()
	f := NewFetcher(HTTPOptions{Deny: noDeny, Insecure: true, RequestsPerSecond: 1000})

	c := Collect(context.Background(), srv.URL+"/", Options{Fetcher: f})
	if c.Status != evidence.StatusBlocked || c.Error != "" {
		t.Fatalf("status %q, error %q", c.Status, c.Error)
	}
	if !strings.Contains(strings.Join(c.Warnings, "\n"), "reset") {
		t.Errorf("no warning about the reset: %q", c.Warnings)
	}

	// A reset after a redirect is not the target refusing the request.
	c = Collect(context.Background(), srv.URL+"/moved", Options{Fetcher: f})
	if c.Status != evidence.StatusError {
		t.Fatalf("after a redirect: status %q", c.Status)
	}
}

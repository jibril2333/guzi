package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// The deploy workflow waits until this response contains the commit it built.
func TestHealthReportsVersion(t *testing.T) {
	h := (&Server{Version: "0123abc", Web: fstest.MapFS{}}).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "0123abc") {
		t.Fatalf("body %q does not contain the version", rec.Body.String())
	}
}

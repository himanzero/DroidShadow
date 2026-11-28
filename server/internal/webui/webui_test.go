package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedWebUIHandler(t *testing.T) {
	h := Handler()

	// 1. Root serves index.html with no-cache header.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("GET / Content-Type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("GET / Cache-Control = %q, want no-cache", cc)
	}
	if !strings.Contains(rec.Body.String(), "DroidShadow") {
		t.Fatalf("GET / body missing DroidShadow title")
	}

	// 2. Extensionless SPA client route falls back to index.html.
	reqSPA := httptest.NewRequest(http.MethodGet, "/snapshots/latest", nil)
	recSPA := httptest.NewRecorder()
	h.ServeHTTP(recSPA, reqSPA)
	if recSPA.Code != http.StatusOK || !strings.Contains(recSPA.Body.String(), "DroidShadow") {
		t.Fatalf("SPA fallback failed: status=%d", recSPA.Code)
	}

	// 3. Missing asset returns 404 rather than HTML fallback.
	reqMissing := httptest.NewRequest(http.MethodGet, "/assets/does-not-exist.js", nil)
	recMissing := httptest.NewRecorder()
	h.ServeHTTP(recMissing, reqMissing)
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("missing asset status = %d, want 404", recMissing.Code)
	}
}

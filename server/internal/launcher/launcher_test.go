package launcher

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestListenWithFallback(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen occupied failed: %v", err)
	}
	defer occupied.Close()

	addr := occupied.Addr().String()

	// Without fallback, binding the occupied port must fail.
	if _, _, err := ListenWithFallback(addr, false); err == nil {
		t.Fatalf("expected error without fallback on occupied addr %s", addr)
	}

	// With fallback, it binds a different available port cleanly.
	fallbackLn, boundAddr, err := ListenWithFallback(addr, true)
	if err != nil {
		t.Fatalf("ListenWithFallback failed: %v", err)
	}
	defer fallbackLn.Close()

	if boundAddr == addr {
		t.Fatalf("expected fallback port distinct from %s", addr)
	}
}

func TestIsHealthyInstanceAndBrowserURL(t *testing.T) {
	if got := BrowserURL("0.0.0.0:8765"); got != "http://127.0.0.1:8765/" {
		t.Fatalf("BrowserURL(0.0.0.0:8765) = %q", got)
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	addr := strings.TrimPrefix(ts.URL, "http://")
	if !IsHealthyInstance(addr, time.Second) {
		t.Fatalf("expected IsHealthyInstance(%s) to be true", addr)
	}
}

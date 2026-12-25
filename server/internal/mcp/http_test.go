package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPStreamableHTTPAndSecurityGuards(t *testing.T) {
	_, apiSrv := setupTestServer(t, true)
	inProcClient := NewInProcessClient(apiSrv.Handler(), "")
	mcpHTTP := NewHTTPHandler(NewServer(inProcClient), "")

	// 1. Initialize + tools/call over POST /mcp succeeds on loopback.
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"droidshadow_status","arguments":{}}}`))
	req.RemoteAddr = "127.0.0.1:52000"
	rec := httptest.NewRecorder()
	mcpHTTP.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp rpcResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("unexpected RPC error: %+v", resp.Error)
	}
	if !strings.Contains(rec.Body.String(), "unlocked") {
		t.Fatalf("expected unlocked status in MCP HTTP response, got %s", rec.Body.String())
	}

	// 2. Notification returns 202 Accepted.
	notifReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	notifReq.RemoteAddr = "127.0.0.1:52000"
	notifRec := httptest.NewRecorder()
	mcpHTTP.ServeHTTP(notifRec, notifReq)
	if notifRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for notification, got %d", notifRec.Code)
	}

	// 3. Non-loopback RemoteAddr rejected (403).
	remoteReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"ping"}`))
	remoteReq.RemoteAddr = "192.168.1.99:52000"
	remoteRec := httptest.NewRecorder()
	mcpHTTP.ServeHTTP(remoteRec, remoteReq)
	if remoteRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback IP, got %d", remoteRec.Code)
	}

	// 4. DNS rebinding Host header rejected (403).
	rebindReq := httptest.NewRequest(http.MethodPost, "http://evil.example.com:8765/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":3,"method":"ping"}`))
	rebindReq.RemoteAddr = "127.0.0.1:52000"
	rebindRec := httptest.NewRecorder()
	mcpHTTP.ServeHTTP(rebindRec, rebindReq)
	if rebindRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for DNS rebinding Host, got %d", rebindRec.Code)
	}

	// 5. Cross-origin browser request rejected (403).
	csrfReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":4,"method":"ping"}`))
	csrfReq.RemoteAddr = "127.0.0.1:52000"
	csrfReq.Header.Set("Origin", "https://evil.example.com")
	csrfRec := httptest.NewRecorder()
	mcpHTTP.ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin Origin header, got %d", csrfRec.Code)
	}

	// 6. Bearer token enforcement when configured.
	authedHTTP := NewHTTPHandler(NewServer(NewInProcessClient(apiSrv.Handler(), "secret-tok")), "secret-tok")
	noTokReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":5,"method":"ping"}`))
	noTokReq.RemoteAddr = "127.0.0.1:52000"
	noTokRec := httptest.NewRecorder()
	authedHTTP.ServeHTTP(noTokRec, noTokReq)
	if noTokRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when bearer token missing, got %d", noTokRec.Code)
	}
}

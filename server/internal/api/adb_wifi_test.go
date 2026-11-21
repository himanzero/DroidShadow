package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"driodshadow/server/internal/adb"
)

type stubWiFiRunner struct {
	mdnsOut       string
	pairOut       string
	connectOut    string
	disconnectOut string
	devicesOut    string
	installOut    string
}

func (r *stubWiFiRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 2 && args[0] == "mdns" && args[1] == "services" {
		return []byte(r.mdnsOut), nil, nil
	}
	if len(args) >= 3 && args[0] == "pair" {
		return []byte(r.pairOut), nil, nil
	}
	if len(args) >= 2 && args[0] == "connect" {
		return []byte(r.connectOut), nil, nil
	}
	if len(args) >= 2 && args[0] == "disconnect" {
		return []byte(r.disconnectOut), nil, nil
	}
	if len(args) >= 2 && args[0] == "devices" {
		return []byte(r.devicesOut), nil, nil
	}
	if len(args) >= 5 && args[0] == "-s" && args[2] == "install" {
		return []byte(r.installOut), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "reverse" {
		return []byte("8765"), nil, nil
	}
	return nil, nil, nil
}

func (r *stubWiFiRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(strings.NewReader("")), func() ([]byte, error) { return nil, nil }, nil
}

func TestWiFiADBEndpoints(t *testing.T) {
	runner := &stubWiFiRunner{
		mdnsOut: `List of discovered mdns services
adb-x6-pair	_adb-tls-pairing._tcp	192.168.1.50:40111
adb-x6-conn	_adb-tls-connect._tcp	192.168.1.50:40222
`,
		pairOut:       "Successfully paired to 192.168.1.50:40111",
		connectOut:    "connected to 192.168.1.50:40222",
		disconnectOut: "disconnected 192.168.1.50:40222",
	}
	srv := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	// 1. GET /api/v1/adb/mdns
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/adb/mdns", nil)
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("mdns expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var mdnsResp struct {
		Available bool              `json:"available"`
		Services  []adb.MDNSService `json:"services"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &mdnsResp); err != nil {
		t.Fatalf("decode mdns: %v", err)
	}
	if !mdnsResp.Available || len(mdnsResp.Services) != 2 {
		t.Fatalf("unexpected mdns response: %+v", mdnsResp)
	}

	// 2. POST /api/v1/adb/pair
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/adb/pair", bytes.NewBufferString(`{"address":"192.168.1.50:40111","code":"123456"}`))
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Successfully paired") {
		t.Fatalf("pair expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. POST /api/v1/adb/pair invalid input returns 400
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/adb/pair", bytes.NewBufferString(`{"address":"invalid","code":"123456"}`))
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid pair expected 400, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 4. POST /api/v1/adb/connect
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/adb/connect", bytes.NewBufferString(`{"address":"192.168.1.50:40222"}`))
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "connected to") {
		t.Fatalf("connect expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 5. POST /api/v1/adb/connect ADB failure text returns 502
	runner.connectOut = "failed to connect to 192.168.1.50:40222"
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/adb/connect", bytes.NewBufferString(`{"address":"192.168.1.50:40222"}`))
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("failed connect expected 502, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 6. POST /api/v1/adb/disconnect
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/adb/disconnect", bytes.NewBufferString(`{"address":"192.168.1.50:40222"}`))
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("disconnect expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 7. POST /api/v1/adb/install-companion
	runner.devicesOut = "List of devices attached\n192.168.1.50:40222\tdevice product:x6 model:PGEM10\n"
	runner.installOut = "Performing Streamed Install\nSuccess"
	tmpAPK := filepath.Join(t.TempDir(), "DriodShadow-v0.3.1-debug.apk")
	if err := os.WriteFile(tmpAPK, []byte("PK\x03\x04"), 0o600); err != nil {
		t.Fatalf("write tmp apk: %v", err)
	}
	body, _ := json.Marshal(map[string]any{"apk_path": tmpAPK})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/adb/install-companion", bytes.NewReader(body))
	req.Host = "127.0.0.1:8765"
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"reverse_ok":true`) {
		t.Fatalf("install-companion expected 200 with reverse_ok, got %d (%s)", rec.Code, rec.Body.String())
	}
}

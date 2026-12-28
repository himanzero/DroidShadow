package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"droidshadow/server/internal/adb"
)

type stubWiFiRunner struct {
	mdnsOut       string
	pairOut       string
	connectOut    string
	disconnectOut string
	devicesOut    string
	installOut    string
	pmPathOut     string
	amStartOut    string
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
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		cmd := strings.Join(args[3:], " ")
		if strings.HasPrefix(cmd, "pm path ") {
			return []byte(r.pmPathOut), nil, nil
		}
		if strings.HasPrefix(cmd, "am start ") {
			return []byte(r.amStartOut), nil, nil
		}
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
	tmpAPK := filepath.Join(t.TempDir(), "DroidShadow-v0.1.0-debug.apk")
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

func TestSSEEventsAndCompanionSync(t *testing.T) {
	tmpRoot := t.TempDir()
	vm, err := NewVaultManager(filepath.Join(tmpRoot, "app.json"))
	if err != nil {
		t.Fatalf("NewVaultManager failed: %v", err)
	}
	runner := &stubWiFiRunner{
		devicesOut: "List of devices attached\nX6SERIAL\tdevice product:x6 model:PGEM10\n",
		pmPathOut:  "package:/data/app/com.droidshadow.companion/base.apk\n",
		amStartOut: "Starting: Intent { act=com.droidshadow.companion.ACTION_SYNC_NOW }\n",
	}
	srv := NewServerWithOptions(nil, "", WithVaultManager(vm), WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Unlock a vault first.
	var st VaultStatus
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/vault/init", "", map[string]string{
		"repo_path": filepath.Join(tmpRoot, "v.shadowrepo"),
		"password":  "pw",
	}, http.StatusOK, &st)

	// Subscribe to SSE /api/v1/events.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatalf("NewRequest failed: %v", err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("SSE GET failed: %v", err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	scanner := bufio.NewScanner(resp.Body)
	var seenBackup, seenDevices bool
	for scanner.Scan() {
		line := scanner.Text()
		if line == "event: adb_backup" {
			seenBackup = true
		}
		if line == "event: adb_devices" {
			seenDevices = true
		}
		if seenBackup && seenDevices {
			break
		}
	}
	if !seenBackup || !seenDevices {
		t.Fatalf("expected initial adb_backup and adb_devices SSE events, got backup=%v devices=%v", seenBackup, seenDevices)
	}

	// Trigger POST /api/v1/adb/sync-companion.
	var syncResp map[string]any
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/adb/sync-companion", "", map[string]any{
		"reverse_port": 8765,
	}, http.StatusAccepted, &syncResp)
	if ok, _ := syncResp["ok"].(bool); !ok {
		t.Fatalf("expected sync-companion ok=true, got %+v", syncResp)
	}
}

func TestSanitizeExcludePatternsAndDefaultExcludes(t *testing.T) {
	cleaned, err := sanitizeExcludePatterns([]string{
		" /sdcard/Android/data/ ",
		"Download\\Temp/",
		"",
		"Android/data",
		"*.tmp",
	})
	if err != nil {
		t.Fatalf("sanitizeExcludePatterns failed: %v", err)
	}
	want := []string{"Android/data", "Download/Temp", "*.tmp"}
	if len(cleaned) != len(want) {
		t.Fatalf("expected %v, got %v", want, cleaned)
	}
	for i := range want {
		if cleaned[i] != want[i] {
			t.Fatalf("expected %v, got %v", want, cleaned)
		}
	}

	if _, err := sanitizeExcludePatterns([]string{"../secret"}); err == nil {
		t.Fatal("expected path traversal pattern to be rejected")
	}

	// Empty slice is preserved (allows clearing defaults explicitly).
	empty, err := sanitizeExcludePatterns([]string{})
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty slice preserved, got len=%d err=%v", len(empty), err)
	}
}

func TestHandleADBMDNSFiltersUnreachableCache(t *testing.T) {
	runner := &stubWiFiRunner{
		mdnsOut: `List of discovered mdns services
adb-x6 (2)	_adb-tls-connect._tcp	192.168.5.205:39821
adb-x6	_adb-tls-connect._tcp	192.168.5.205:41501
`,
	}
	srv := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runner)))
	srv.mdnsReachable = func(addr string) bool {
		return addr == "192.168.5.205:39821"
	}
	defer srv.Close()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/adb/mdns", nil)
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		Services []adb.MDNSService `json:"services"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode resp failed: %v", err)
	}
	if len(resp.Services) != 1 || resp.Services[0].Address != "192.168.5.205:39821" {
		t.Fatalf("expected only reachable 192.168.5.205:39821, got %+v", resp.Services)
	}
}

func TestADBExcludesEndpointsWithoutADBDevice(t *testing.T) {
	runner := &stubWiFiRunner{
		devicesOut: "List of devices attached\n",
	}
	srv := NewServerWithOptions(
		nil,
		"",
		WithDataDir(t.TempDir()),
		WithADBClient(adb.NewClientWithRunner(runner)),
	)
	defer srv.Close()

	// PUT without serial and without attached ADB device still saves to server excludes.json cleanly.
	putRec := httptest.NewRecorder()
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/adb/excludes", bytes.NewBufferString(`{"serial":"","excludes":["Download/Temp","*.log"],"updated_at":1700001234}`))
	srv.Handler().ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/adb/excludes expected 200, got %d (%s)", putRec.Code, putRec.Body.String())
	}
	var putResp struct {
		OK             bool     `json:"ok"`
		PushedToDevice bool     `json:"pushed_to_device"`
		Excludes       []string `json:"excludes"`
		UpdatedAt      int64    `json:"updated_at"`
	}
	if err := json.Unmarshal(putRec.Body.Bytes(), &putResp); err != nil {
		t.Fatalf("decode put excludes resp: %v", err)
	}
	if !putResp.OK || putResp.PushedToDevice || len(putResp.Excludes) != 2 || putResp.UpdatedAt != 1700001234 {
		t.Fatalf("unexpected put excludes response: %+v", putResp)
	}

	// GET without serial returns the saved server excludes cleanly.
	getRec := httptest.NewRecorder()
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/adb/excludes", nil)
	srv.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/adb/excludes expected 200, got %d (%s)", getRec.Code, getRec.Body.String())
	}
	var getResp struct {
		Serial    string   `json:"serial"`
		Exists    bool     `json:"exists"`
		Excludes  []string `json:"excludes"`
		UpdatedAt int64    `json:"updated_at"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("decode get excludes resp: %v", err)
	}
	if !getResp.Exists || getResp.UpdatedAt != 1700001234 || len(getResp.Excludes) != 2 || getResp.Excludes[0] != "Download/Temp" {
		t.Fatalf("unexpected get excludes response: %+v", getResp)
	}
}

type staleMDNSRunner struct {
	devicesOut string
	restarted  bool
	killCount  int
	startCount int
}

func (r *staleMDNSRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 1 && args[0] == "kill-server" {
		r.killCount++
		return nil, nil, nil
	}
	if len(args) >= 1 && args[0] == "start-server" {
		r.startCount++
		r.restarted = true
		return nil, nil, nil
	}
	if len(args) >= 2 && args[0] == "mdns" && args[1] == "services" {
		if !r.restarted {
			return []byte("List of discovered mdns services\n"), nil, nil
		}
		return []byte("List of discovered mdns services\nadb-phone\t_adb-tls-connect._tcp\t192.168.1.88:38961\n"), nil, nil
	}
	if len(args) >= 1 && args[0] == "devices" {
		return []byte(r.devicesOut), nil, nil
	}
	return nil, nil, nil
}

func (r *staleMDNSRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(strings.NewReader("")), func() ([]byte, error) { return nil, nil }, nil
}

func TestADBMDNSAutoRecovery(t *testing.T) {
	// 1. When adb mdns is empty, no devices are attached, and system mDNS sees a phone,
	//    the server auto-restarts adb and returns the refreshed services.
	runner := &staleMDNSRunner{devicesOut: "List of devices attached\n"}
	srv := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()
	srv.mdnsSystemProbe = func(ctx context.Context) bool { return true }

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/adb/mdns", nil)
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		Available    bool              `json:"available"`
		RestartedADB bool              `json:"restarted_adb"`
		Services     []adb.MDNSService `json:"services"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode resp: %v", err)
	}
	if !resp.Available || !resp.RestartedADB || len(resp.Services) != 1 {
		t.Fatalf("expected auto-recovery with 1 service, got %+v", resp)
	}
	if runner.killCount != 1 || runner.startCount != 1 {
		t.Fatalf("expected 1 kill/start cycle, got kill=%d start=%d", runner.killCount, runner.startCount)
	}

	// 2. When an active device is already connected, never restart adb.
	runnerBusy := &staleMDNSRunner{devicesOut: "List of devices attached\nUSB123456\tdevice product:x\n"}
	srvBusy := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runnerBusy)))
	defer srvBusy.Close()
	srvBusy.mdnsSystemProbe = func(ctx context.Context) bool { return true }

	recBusy := httptest.NewRecorder()
	reqBusy := httptest.NewRequest(http.MethodGet, "/api/v1/adb/mdns", nil)
	srvBusy.Handler().ServeHTTP(recBusy, reqBusy)
	if runnerBusy.killCount != 0 || runnerBusy.startCount != 0 {
		t.Fatalf("expected no adb restart when device is connected, got kill=%d start=%d", runnerBusy.killCount, runnerBusy.startCount)
	}
}

func TestHandleADBRestartServer(t *testing.T) {
	runner := &staleMDNSRunner{devicesOut: "List of devices attached\n"}
	srv := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	// 1. Restart succeeds when idle and invokes kill-server + start-server.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/adb/restart-server", nil)
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if runner.killCount != 1 || runner.startCount != 1 {
		t.Fatalf("expected 1 kill/start cycle, got kill=%d start=%d", runner.killCount, runner.startCount)
	}

	// 2. Restart is rejected with 409 Conflict when an ADB backup is running.
	srv.adbMu.Lock()
	srv.adbState.State = "running"
	srv.adbMu.Unlock()

	recConflict := httptest.NewRecorder()
	reqConflict := httptest.NewRequest(http.MethodPost, "/api/v1/adb/restart-server", nil)
	srv.Handler().ServeHTTP(recConflict, reqConflict)
	if recConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 when backup running, got %d (%s)", recConflict.Code, recConflict.Body.String())
	}
	if runner.killCount != 1 || runner.startCount != 1 {
		t.Fatalf("expected no extra kill/start during active backup, got kill=%d start=%d", runner.killCount, runner.startCount)
	}
}

type ownedServerMockRunner struct {
	mockADBRunner
	killOwnedCalls int
}

func (r *ownedServerMockRunner) KillOwnedServer(_ context.Context) (bool, error) {
	r.killOwnedCalls++
	return true, nil
}

func TestServerCloseKillsOwnedADBServer(t *testing.T) {
	runner := &ownedServerMockRunner{}
	srv := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runner)))
	srv.Close()
	if runner.killOwnedCalls != 1 {
		t.Fatalf("expected Server.Close to invoke KillOwnedServer once, got %d", runner.killOwnedCalls)
	}
}

func TestFindBestAPKInDirPriority(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"other.apk",
		"DroidShadow-v0.1.0-release-unsigned.apk",
		"DroidShadow-v0.1.0-debug.apk",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("apk"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	got := findBestAPKInDir(dir)
	if filepath.Base(got) != "DroidShadow-v0.1.0-debug.apk" {
		t.Fatalf("expected debug APK when only unsigned release exists, got %q", got)
	}

	if err := os.WriteFile(filepath.Join(dir, "DroidShadow-v0.1.0-release.apk"), []byte("apk"), 0o644); err != nil {
		t.Fatalf("write signed release apk: %v", err)
	}
	got2 := findBestAPKInDir(dir)
	if filepath.Base(got2) != "DroidShadow-v0.1.0-release.apk" {
		t.Fatalf("expected signed release APK to take priority over debug, got %q", got2)
	}
}

func TestHandleADBInstallCompanionMultipartUpload(t *testing.T) {
	runner := &stubWiFiRunner{
		devicesOut: "List of devices attached\nUSB123\tdevice product:x6 model:PGEM10\n",
		installOut: "Performing Streamed Install\nSuccess",
	}
	srv := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	// 1. Valid .apk upload installs via temp file and returns 200.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("serial", "USB123")
	part, err := mw.CreateFormFile("apk", "DroidShadow-v0.1.0-release.apk")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write([]byte("fake-apk-bytes")); err != nil {
		t.Fatalf("write apk bytes: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("mw.Close: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/adb/install-companion", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on multipart .apk install, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Non-.apk upload is rejected with 400.
	var badBody bytes.Buffer
	mwBad := multipart.NewWriter(&badBody)
	badPart, _ := mwBad.CreateFormFile("apk", "malware.txt")
	_, _ = badPart.Write([]byte("hello"))
	_ = mwBad.Close()

	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/adb/install-companion", &badBody)
	reqBad.Header.Set("Content-Type", mwBad.FormDataContentType())
	recBad := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on non-.apk upload, got %d (%s)", recBad.Code, recBad.Body.String())
	}
}

func TestADBConnectFailureDiagnostics(t *testing.T) {
	t.Run("pairing_required when TCP reachable and discovers pairing mDNS port", func(t *testing.T) {
		runner := &stubWiFiRunner{
			connectOut: "failed to connect to 192.168.5.205:41491",
			mdnsOut: `List of discovered mdns services
adb-x6-pair	_adb-tls-pairing._tcp	192.168.5.205:44123
adb-x6-conn	_adb-tls-connect._tcp	192.168.5.205:41491
`,
		}
		srv := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runner)))
		defer srv.Close()
		srv.connectTCPProbe = func(addr string) tcpProbeOutcome { return tcpProbeReachable }
		srv.adbLogTLSCheck = func(addr string) bool { return true }
		srv.mdnsReachable = func(addr string) bool { return true }

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/adb/connect", bytes.NewBufferString(`{"address":"192.168.5.205:41491"}`))
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("expected 502, got %d (%s)", rec.Code, rec.Body.String())
		}
		var resp struct {
			Error   string         `json:"error"`
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode resp: %v", err)
		}
		if resp.Code != adbErrCodePairingRequired {
			t.Fatalf("expected code %q, got %q (%s)", adbErrCodePairingRequired, resp.Code, rec.Body.String())
		}
		if resp.Details["pairing_address"] != "192.168.5.205:44123" {
			t.Fatalf("expected pairing_address 192.168.5.205:44123, got %+v", resp.Details)
		}
		if resp.Details["tls_cert_rejected"] != true || resp.Details["tcp_reachable"] != true {
			t.Fatalf("expected tls_cert_rejected and tcp_reachable true, got %+v", resp.Details)
		}
	})

	t.Run("port_refused suggests updated mDNS port on same IP", func(t *testing.T) {
		runner := &stubWiFiRunner{
			connectOut: "failed to connect to '192.168.5.205:42047': Connection refused",
			mdnsOut: `List of discovered mdns services
adb-x6-conn	_adb-tls-connect._tcp	192.168.5.205:41491
`,
		}
		srv := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runner)))
		defer srv.Close()
		srv.connectTCPProbe = func(addr string) tcpProbeOutcome { return tcpProbeRefused }
		srv.mdnsReachable = func(addr string) bool { return addr == "192.168.5.205:41491" }

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/adb/connect", bytes.NewBufferString(`{"address":"192.168.5.205:42047"}`))
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("expected 502, got %d (%s)", rec.Code, rec.Body.String())
		}
		var resp struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode resp: %v", err)
		}
		if resp.Code != adbErrCodePortRefused {
			t.Fatalf("expected code %q, got %q", adbErrCodePortRefused, resp.Code)
		}
		if resp.Details["suggested_address"] != "192.168.5.205:41491" {
			t.Fatalf("expected suggested_address 192.168.5.205:41491, got %+v", resp.Details)
		}
	})

	t.Run("network_unreachable when TCP probe times out", func(t *testing.T) {
		runner := &stubWiFiRunner{
			connectOut: "unable to connect to 192.168.5.205:41491: Operation timed out",
		}
		srv := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runner)))
		defer srv.Close()
		srv.connectTCPProbe = func(addr string) tcpProbeOutcome { return tcpProbeUnreachable }

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/adb/connect", bytes.NewBufferString(`{"address":"192.168.5.205:41491"}`))
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("expected 502, got %d (%s)", rec.Code, rec.Body.String())
		}
		var resp struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode resp: %v", err)
		}
		if resp.Code != adbErrCodeNetworkUnreachable {
			t.Fatalf("expected code %q, got %q", adbErrCodeNetworkUnreachable, resp.Code)
		}
	})
}

func TestParseADBLogTLSCertRejection(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 7, 0, 0, time.Local)
	recentLog := `12-28 09:06:57.798 99831 32847197 I adb : tls_connection.cpp:211 [client]: Starting adbwifi tls handshake
12-28 09:06:57.826 99831 32847197 E adb : tls_connection.cpp:290 [client]: Post-handshake SSL_peek failed [SSLV3_ALERT_CERTIFICATE_UNKNOWN]
12-28 09:06:57.827 99831 32847197 I adb : transport.cpp:1123 kicking transport 0x101ba5a60 192.168.5.205:41491
`
	if !parseADBLogTLSCertRejection(recentLog, "192.168.5.205:41491", now) {
		t.Fatal("expected recent matching cert rejection to return true")
	}
	if parseADBLogTLSCertRejection(recentLog, "192.168.5.205:9999", now) {
		t.Fatal("expected non-matching addr to return false")
	}
	staleNow := time.Date(2026, 12, 28, 9, 10, 0, 0, time.Local)
	if parseADBLogTLSCertRejection(recentLog, "192.168.5.205:41491", staleNow) {
		t.Fatal("expected stale cert rejection (>30s old) to return false")
	}
}

func TestADBKeyChangeDetectionLifecycle(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "adbkey.pub")
	if err := os.WriteFile(keyPath, []byte("QAAA_KEY_V1 user@mac\n"), 0o644); err != nil {
		t.Fatalf("write key v1: %v", err)
	}

	runner := &stubWiFiRunner{
		mdnsOut: "List of discovered mdns services\n",
		pairOut: "Successfully paired to 192.168.5.205:44123",
	}
	srv := NewServerWithOptions(
		nil,
		"",
		WithDataDir(filepath.Join(tmpDir, "data")),
		WithADBClient(adb.NewClientWithRunner(runner)),
	)
	defer srv.Close()
	srv.adbKeyPubPath = keyPath

	checkMDNS := func() bool {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/adb/mdns", nil)
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("mdns expected 200, got %d", rec.Code)
		}
		var resp struct {
			ADBKeyChanged bool `json:"adb_key_changed"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode mdns: %v", err)
		}
		return resp.ADBKeyChanged
	}

	// 1. First observation records baseline quietly without alarming.
	if checkMDNS() {
		t.Fatal("expected first observation to have adb_key_changed=false")
	}

	// 2. Regenerating adbkey.pub triggers adb_key_changed=true.
	if err := os.WriteFile(keyPath, []byte("QAAA_KEY_V2 user@mac\n"), 0o644); err != nil {
		t.Fatalf("write key v2: %v", err)
	}
	if !checkMDNS() {
		t.Fatal("expected adb_key_changed=true after adbkey.pub changed")
	}

	// 3. Successful pair acknowledges the new key and clears adb_key_changed.
	pairRec := httptest.NewRecorder()
	pairReq := httptest.NewRequest(http.MethodPost, "/api/v1/adb/pair", bytes.NewBufferString(`{"address":"192.168.5.205:44123","code":"123456"}`))
	srv.Handler().ServeHTTP(pairRec, pairReq)
	if pairRec.Code != http.StatusOK {
		t.Fatalf("pair expected 200, got %d (%s)", pairRec.Code, pairRec.Body.String())
	}
	if checkMDNS() {
		t.Fatal("expected adb_key_changed=false after successful pair")
	}
}

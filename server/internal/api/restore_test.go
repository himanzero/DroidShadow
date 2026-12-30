package api

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/repo"
)

type stubRestoreADBRunner struct {
	mu           sync.Mutex
	devicesOut   string
	files        map[string][]byte
	hasCompanion bool
	shellCmds    []string
}

func (r *stubRestoreADBRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(args) >= 2 && args[0] == "devices" {
		return []byte(r.devicesOut), nil, nil
	}
	rest := args
	if len(rest) >= 2 && rest[0] == "-s" {
		rest = rest[2:]
	}
	if len(rest) >= 3 && rest[0] == "push" {
		data, err := os.ReadFile(rest[1])
		if err != nil {
			return nil, []byte(err.Error()), err
		}
		if r.files == nil {
			r.files = make(map[string][]byte)
		}
		r.files[rest[2]] = data
		return []byte("1 file pushed"), nil, nil
	}
	if len(rest) >= 2 && rest[0] == "shell" {
		cmd := strings.Join(rest[1:], " ")
		r.shellCmds = append(r.shellCmds, cmd)
		if strings.HasPrefix(cmd, "pm path ") {
			if r.hasCompanion {
				return []byte("package:/data/app/com.droidshadow.companion/base.apk\n"), nil, nil
			}
			return nil, nil, fmt.Errorf("exit status 1")
		}
		if strings.HasPrefix(cmd, "am start ") {
			return []byte("Starting: Intent { act=com.droidshadow.companion.ACTION_RESTORE_PERSONAL }"), nil, nil
		}
		if strings.HasPrefix(cmd, "mkdir -p ") {
			return nil, nil, nil
		}
		if strings.HasPrefix(cmd, "find ") {
			var out strings.Builder
			for p, data := range r.files {
				if strings.HasPrefix(p, "/sdcard/Restored/") {
					rel := strings.TrimPrefix(p, "/sdcard/Restored/")
					fmt.Fprintf(&out, "%d %d 660 %s\n", len(data), int64(1700000000), path.Join("/sdcard/Restored/.", rel))
				}
			}
			out.WriteString("__DS_SCAN_EOF__:0\n")
			return []byte(out.String()), nil, nil
		}
	}
	return nil, nil, nil
}

func (r *stubRestoreADBRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) { return nil, nil }, nil
}

func waitRestoreDone(t *testing.T, client *http.Client, baseURL string) RestoreJobState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var st RestoreJobState
		doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/restore/status", "", nil, http.StatusOK, &st)
		if st.State != "running" {
			return st
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("restore job did not finish within 5s")
	return RestoreJobState{}
}

func TestRestoreLocalADBPushZipCancelAndSSE(t *testing.T) {
	r := openTestRepo(t)
	runner := &stubRestoreADBRunner{
		devicesOut: "List of devices attached\nX6SERIAL\tdevice product:x6 model:PGEM10\n",
		files: map[string][]byte{
			"/sdcard/Restored/DCIM/a.jpg": []byte("keep-on-phone"),
		},
	}
	srv := NewServerWithOptions(r, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	resImg, err := r.PutStream(bytes.NewReader([]byte("photo-payload")))
	if err != nil {
		t.Fatalf("PutStream img failed: %v", err)
	}
	resDoc, err := r.PutStream(bytes.NewReader([]byte("doc-payload")))
	if err != nil {
		t.Fatalf("PutStream doc failed: %v", err)
	}
	snap := &repo.Snapshot{
		ID:       "20261121T140000Z-aaaa1111",
		DeviceID: "X6SERIAL",
		Source:   "adb",
		Files: []repo.FileEntry{
			{Path: "DCIM/a.jpg", Size: resImg.TotalBytes, Chunks: resImg.Chunks, ContentHash: resImg.ContentHash},
			{Path: "Documents/b.txt", Size: resDoc.TotalBytes, Chunks: resDoc.Chunks, ContentHash: resDoc.ContentHash},
		},
	}
	if err := r.WriteSnapshot(snap); err != nil {
		t.Fatalf("WriteSnapshot failed: %v", err)
	}

	// 1. Verify SSE emits initial restore_state event.
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/v1/events", nil)
	sseResp, err := client.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE GET failed: %v", err)
	}
	scanner := bufio.NewScanner(sseResp.Body)
	seenRestoreEvent := false
	for scanner.Scan() {
		if scanner.Text() == "event: restore_state" {
			seenRestoreEvent = true
			break
		}
	}
	_ = sseResp.Body.Close()
	if !seenRestoreEvent {
		t.Fatalf("expected initial restore_state event from SSE")
	}

	// 2. Local selective restore (Documents only).
	localDest := t.TempDir()
	var initLocal RestoreJobState
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/snapshots/"+snap.ID+"/restore", "", map[string]any{
		"target":   "local",
		"dest_dir": localDest,
		"paths":    []string{"Documents"},
		"conflict": "skip",
	}, http.StatusAccepted, &initLocal)

	doneLocal := waitRestoreDone(t, client, ts.URL)
	if doneLocal.State != "succeeded" || doneLocal.RestoredFiles != 1 || doneLocal.SkippedFiles != 0 {
		t.Fatalf("unexpected local restore state: %+v", doneLocal)
	}
	gotDoc, err := os.ReadFile(filepath.Join(localDest, "Documents", "b.txt"))
	if err != nil || string(gotDoc) != "doc-payload" {
		t.Fatalf("local restored doc mismatch: err=%v got=%q", err, string(gotDoc))
	}
	if _, err := os.Stat(filepath.Join(localDest, "DCIM", "a.jpg")); !os.IsNotExist(err) {
		t.Fatalf("expected unselected DCIM/a.jpg not to be restored locally")
	}

	// 3. Reject non-loopback local restore.
	nonLocalReq := httptest.NewRequest(http.MethodPost, "/api/v1/snapshots/"+snap.ID+"/restore", bytes.NewBufferString(`{"target":"local"}`))
	nonLocalReq.RemoteAddr = "192.168.1.99:50000"
	nonLocalRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(nonLocalRec, nonLocalReq)
	if nonLocalRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback local restore, got %d", nonLocalRec.Code)
	}

	// 4. ADB push restore in skip mode preserves existing /sdcard/Restored/DCIM/a.jpg and pushes Documents/b.txt.
	var initADB RestoreJobState
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/snapshots/"+snap.ID+"/restore", "", map[string]any{
		"target":      "adb",
		"remote_root": "/sdcard/Restored",
		"conflict":    "skip",
	}, http.StatusAccepted, &initADB)

	doneADB := waitRestoreDone(t, client, ts.URL)
	if doneADB.State != "succeeded" || doneADB.RestoredFiles != 1 || doneADB.SkippedFiles != 1 {
		t.Fatalf("unexpected adb restore state: %+v", doneADB)
	}
	runner.mu.Lock()
	gotPhoneImg := string(runner.files["/sdcard/Restored/DCIM/a.jpg"])
	gotPhoneDoc := string(runner.files["/sdcard/Restored/Documents/b.txt"])
	runner.mu.Unlock()
	if gotPhoneImg != "keep-on-phone" || gotPhoneDoc != "doc-payload" {
		t.Fatalf("unexpected phone files after adb restore: img=%q doc=%q", gotPhoneImg, gotPhoneDoc)
	}

	// 5. ZIP archive download for selected paths.
	zipResp, err := client.Post(ts.URL+"/api/v1/snapshots/"+snap.ID+"/zip", "application/json", bytes.NewBufferString(`{"paths":["DCIM/a.jpg"]}`))
	if err != nil {
		t.Fatalf("POST zip failed: %v", err)
	}
	zipBytes, _ := io.ReadAll(zipResp.Body)
	_ = zipResp.Body.Close()
	if zipResp.StatusCode != http.StatusOK || zipResp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("unexpected zip status/header: %d %q", zipResp.StatusCode, zipResp.Header.Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil || len(zr.File) != 1 || zr.File[0].Name != "DCIM/a.jpg" {
		t.Fatalf("unexpected zip entries: err=%v len=%d", err, len(zr.File))
	}

	// 6. Cancel endpoint returns 200 cleanly when idle.
	var cancelOut RestoreJobState
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/restore/cancel", "", nil, http.StatusOK, &cancelOut)
}

func TestADBRestoreCompanionEndpoint(t *testing.T) {
	r := openTestRepo(t)
	runner := &stubRestoreADBRunner{
		devicesOut:   "List of devices attached\nX6SERIAL\tdevice product:x6 model:PGEM10\n",
		hasCompanion: true,
	}
	srv := NewServerWithOptions(r, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	contactsRes, err := r.PutStream(bytes.NewReader([]byte(`[{"id":"1","display_name":"Alice","phones":["13800138000"]},{"id":"2","display_name":"Bob","phones":["13900139000"]}]`)))
	if err != nil {
		t.Fatalf("PutStream contacts failed: %v", err)
	}
	snap := repo.Snapshot{
		ID:        "snap-personal-001",
		DeviceID:  "X6SERIAL",
		CreatedAt: time.Now().UTC(),
		Structured: map[string]repo.BlobRef{
			"contacts": {
				Name:        "contacts.json",
				Size:        contactsRes.TotalBytes,
				Chunks:      contactsRes.Chunks,
				ContentHash: contactsRes.ContentHash,
			},
		},
	}
	if err := r.WriteSnapshot(&snap); err != nil {
		t.Fatalf("WriteSnapshot failed: %v", err)
	}

	var out struct {
		OK            bool     `json:"ok"`
		Serial        string   `json:"serial"`
		SnapshotID    string   `json:"snapshot_id"`
		Kinds         []string `json:"kinds"`
		FilterID      string   `json:"filter_id"`
		SelectedCount int      `json:"selected_count"`
	}
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/adb/restore-companion", "", map[string]any{
		"snapshot_id": snap.ID,
		"record_ids": map[string][]string{
			"contacts": {"2"},
		},
	}, http.StatusAccepted, &out)
	if !out.OK || out.Serial != "X6SERIAL" || out.SnapshotID != snap.ID || len(out.Kinds) != 1 || out.Kinds[0] != "contacts" || out.FilterID == "" || out.SelectedCount != 1 {
		t.Fatalf("unexpected restore-companion response: %+v", out)
	}

	// Verify GET /structured/contacts?filter_id=... returns only selected contact id "2".
	filteredResp, err := client.Get(ts.URL + "/api/v1/snapshots/" + snap.ID + "/structured/contacts?filter_id=" + out.FilterID)
	if err != nil {
		t.Fatalf("GET filtered contacts failed: %v", err)
	}
	filteredBody, _ := io.ReadAll(filteredResp.Body)
	_ = filteredResp.Body.Close()
	if filteredResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for filtered contacts, got %d (%s)", filteredResp.StatusCode, string(filteredBody))
	}
	if !strings.Contains(string(filteredBody), `"Bob"`) || strings.Contains(string(filteredBody), `"Alice"`) {
		t.Fatalf("expected only Bob in filtered contacts, got %s", string(filteredBody))
	}

	// Missing requested dataset -> 400
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/adb/restore-companion", "", map[string]any{
		"snapshot_id": snap.ID,
		"kinds":       []string{"sms"},
	}, http.StatusBadRequest, nil)

	// Missing companion APK -> 404 companion_not_installed
	runner.mu.Lock()
	runner.hasCompanion = false
	runner.mu.Unlock()
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/adb/restore-companion", "", map[string]any{
		"snapshot_id": snap.ID,
	}, http.StatusNotFound, nil)
}

type wirelessSyncCompanionRunner struct {
	mu           sync.Mutex
	reverseErr   error
	amStartCmds  []string
}

func (r *wirelessSyncCompanionRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(args) >= 1 && args[0] == "devices" {
		return []byte("List of devices attached\n192.168.5.205:41789\tdevice product:PGEM10 model:PGEM10 device:OP528BL1\n"), nil, nil
	}
	if len(args) >= 3 && args[0] == "-s" && args[2] == "reverse" {
		if r.reverseErr != nil {
			return nil, []byte("error: closed"), r.reverseErr
		}
		return []byte(""), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		cmd := strings.Join(args[3:], " ")
		if strings.HasPrefix(cmd, "pm path ") {
			return []byte("package:/data/app/com.droidshadow.companion/base.apk\n"), nil, nil
		}
		if strings.HasPrefix(cmd, "am start ") {
			r.amStartCmds = append(r.amStartCmds, cmd)
			return []byte("Starting: Intent { act=com.droidshadow.companion.ACTION_SYNC_NOW }"), nil, nil
		}
		return []byte(""), nil, nil
	}
	return nil, nil, nil
}

func (r *wirelessSyncCompanionRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) { return nil, nil }, nil
}

func TestHandleADBSyncCompanionWirelessPreferLanAndReverseFailure(t *testing.T) {
	r := openTestRepo(t)
	runner := &wirelessSyncCompanionRunner{reverseErr: fmt.Errorf("exit status 1")}
	srv := NewServerWithOptions(r, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. When adb reverse fails on a wireless device, sync-companion omits --ei server_port and sets --ez prefer_lan true.
	var resp1 struct {
		OK        bool `json:"ok"`
		ReverseOK bool `json:"reverse_ok"`
	}
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/adb/sync-companion", "", map[string]any{}, http.StatusAccepted, &resp1)
	if !resp1.OK || resp1.ReverseOK {
		t.Fatalf("expected ok=true reverse_ok=false, got %+v", resp1)
	}
	if len(runner.amStartCmds) != 1 {
		t.Fatalf("expected 1 am start call, got %d", len(runner.amStartCmds))
	}
	cmd1 := runner.amStartCmds[0]
	if !strings.Contains(cmd1, "--ez prefer_lan true") || strings.Contains(cmd1, "--ei server_port") {
		t.Fatalf("expected prefer_lan=true and omitted server_port when reverse fails, got: %s", cmd1)
	}

	// 2. When adb reverse succeeds on wireless, both --ez prefer_lan true and --ei server_port are included.
	runner.mu.Lock()
	runner.reverseErr = nil
	runner.amStartCmds = nil
	runner.mu.Unlock()
	var resp2 struct {
		OK        bool `json:"ok"`
		ReverseOK bool `json:"reverse_ok"`
	}
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/adb/sync-companion", "", map[string]any{"reverse_port": 8765}, http.StatusAccepted, &resp2)
	if !resp2.OK || !resp2.ReverseOK {
		t.Fatalf("expected ok=true reverse_ok=true, got %+v", resp2)
	}
	if len(runner.amStartCmds) != 1 {
		t.Fatalf("expected 1 am start call, got %d", len(runner.amStartCmds))
	}
	cmd2 := runner.amStartCmds[0]
	if !strings.Contains(cmd2, "--ez prefer_lan true") || !strings.Contains(cmd2, "--ei server_port 8765") {
		t.Fatalf("expected prefer_lan=true and server_port=8765 when reverse succeeds, got: %s", cmd2)
	}
}

type reverseWatchdogMockRunner struct {
	mu              sync.Mutex
	probeFailUntil  int
	probeCalls      int
	disconnectCalls int
	connectCalls    int
	reverseCalls    int
}

func (r *reverseWatchdogMockRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(args) >= 1 && args[0] == "disconnect" {
		r.disconnectCalls++
		return []byte("disconnected"), nil, nil
	}
	if len(args) >= 1 && args[0] == "connect" {
		r.connectCalls++
		return []byte("connected to 192.168.5.205:41789"), nil, nil
	}
	if len(args) >= 3 && args[0] == "-s" && args[2] == "reverse" {
		r.reverseCalls++
		return []byte(""), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" && args[3] == "echo ok" {
		r.probeCalls++
		if r.probeCalls <= r.probeFailUntil {
			return nil, []byte("error: closed"), fmt.Errorf("exit status 1")
		}
		return []byte("ok\n"), nil, nil
	}
	return []byte(""), nil, nil
}

func (r *reverseWatchdogMockRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) { return nil, nil }, nil
}

func TestReverseTunnelWatchdogHealsDroppedLinkAndIgnoresStaleCommit(t *testing.T) {
	origTick := reverseWatchdogTickInterval
	origIdle := reverseWatchdogIdleThreshold
	origMax := reverseWatchdogMaxDuration
	origProbe := reverseWatchdogProbeTimeout
	reverseWatchdogTickInterval = 15 * time.Millisecond
	reverseWatchdogIdleThreshold = 10 * time.Millisecond
	reverseWatchdogMaxDuration = 3 * time.Second
	reverseWatchdogProbeTimeout = 500 * time.Millisecond
	defer func() {
		reverseWatchdogTickInterval = origTick
		reverseWatchdogIdleThreshold = origIdle
		reverseWatchdogMaxDuration = origMax
		reverseWatchdogProbeTimeout = origProbe
	}()

	r := openTestRepo(t)
	runner := &reverseWatchdogMockRunner{probeFailUntil: 1}
	client := adb.NewClientWithRunner(runner)
	srv := NewServerWithOptions(r, "", WithADBClient(client))
	defer srv.Close()

	// Seed a STALE "committed" state from an earlier sync before watchdog starts;
	// watchdog must NOT exit immediately because of the prior session's commit.
	srv.wirelessMu.Lock()
	srv.wirelessState = WirelessSyncState{
		State:      "committed",
		SessionID:  "old-session-id",
		SnapshotID: "snap-old",
		UpdatedAt:  time.Now().UTC().Add(-time.Minute),
	}
	srv.wirelessMu.Unlock()

	srv.startReverseTunnelWatchdog(client, "192.168.5.205:41789", "HW123", 8765, true, false)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runner.mu.Lock()
		revs := runner.reverseCalls
		conns := runner.connectCalls
		runner.mu.Unlock()
		if revs >= 1 && conns >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	runner.mu.Lock()
	revs := runner.reverseCalls
	conns := runner.connectCalls
	discs := runner.disconnectCalls
	runner.mu.Unlock()
	if conns < 1 || discs < 1 || revs < 1 {
		t.Fatalf("expected watchdog to disconnect, reconnect, and re-apply reverse; got discs=%d conns=%d revs=%d", discs, conns, revs)
	}

	// Emitting a NEW committed session should stop the watchdog cleanly.
	srv.wirelessMu.Lock()
	srv.wirelessState = WirelessSyncState{
		State:      "committed",
		SessionID:  "new-session-id",
		SnapshotID: "snap-new",
		UpdatedAt:  time.Now().UTC(),
	}
	srv.wirelessMu.Unlock()

	done := make(chan struct{})
	go func() {
		srv.reverseWatchdogWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("expected watchdog to exit promptly after new session committed")
	}

	// Verify prepareWirelessReverseSerial does NOT disconnect when probe succeeds.
	healthyRunner := &reverseWatchdogMockRunner{probeFailUntil: 0}
	gotSerial := prepareWirelessReverseSerial(context.Background(), adb.NewClientWithRunner(healthyRunner), "192.168.5.205:41789", "HW123")
	if gotSerial != "192.168.5.205:41789" {
		t.Fatalf("unexpected serial: %q", gotSerial)
	}
	healthyRunner.mu.Lock()
	if healthyRunner.disconnectCalls != 0 || healthyRunner.connectCalls != 0 || healthyRunner.probeCalls != 1 {
		t.Fatalf("healthy pre-trigger probe must not disconnect/reconnect: %+v", healthyRunner)
	}
	healthyRunner.mu.Unlock()
}

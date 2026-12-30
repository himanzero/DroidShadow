package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/chunker"
	"droidshadow/server/internal/repo"
)

type parsedSSEFrame struct {
	Event string
	Data  string
}

func startSSECollector(t *testing.T, url, token string) (<-chan parsedSSEFrame, func()) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		cancel()
		t.Fatalf("new SSE request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("GET %s failed: %v", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("expected 200 on SSE, got %d", resp.StatusCode)
	}

	ch := make(chan parsedSSEFrame, 64)
	go func() {
		defer close(ch)
		defer resp.Body.Close()

		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		eventName := "message"
		var dataLines []string
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if len(dataLines) > 0 {
					ch <- parsedSSEFrame{
						Event: eventName,
						Data:  strings.Join(dataLines, "\n"),
					}
				}
				eventName = "message"
				dataLines = nil
				continue
			}
			if strings.HasPrefix(line, ":") {
				continue
			}
			if strings.HasPrefix(line, "event:") {
				eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			} else if strings.HasPrefix(line, "data:") {
				dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
		}
	}()

	return ch, func() {
		cancel()
		_ = resp.Body.Close()
	}
}

func waitForWirelessEvent(t *testing.T, ch <-chan parsedSSEFrame, wantPhase string) WirelessSyncState {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case frame, ok := <-ch:
			if !ok {
				t.Fatalf("SSE stream closed before receiving wireless_sync phase %q", wantPhase)
			}
			if frame.Event != "wireless_sync" {
				continue
			}
			var st WirelessSyncState
			if err := json.Unmarshal([]byte(frame.Data), &st); err != nil {
				t.Fatalf("unmarshal wireless_sync frame %q: %v", frame.Data, err)
			}
			if st.Phase == wantPhase {
				return st
			}
		case <-deadline:
			t.Fatalf("timed out waiting for wireless_sync phase %q", wantPhase)
		}
	}
}

func TestWirelessSyncSSELifecycle(t *testing.T) {
	r := openTestRepo(t)
	const token = "sse-test-token"
	srv := NewServer(r, token)
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	events, stopSSE := startSSECollector(t, ts.URL+"/api/v1/events", token)
	defer stopSSE()

	// Wait until the initial SSE handshake frame (adb_backup) is received so the client is subscribed.
	deadline := time.After(3 * time.Second)
	for subscribed := false; !subscribed; {
		select {
		case frame, ok := <-events:
			if !ok {
				t.Fatalf("SSE stream closed during handshake")
			}
			if frame.Event == "adb_backup" {
				subscribed = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for initial SSE handshake")
		}
	}

	client := ts.Client()

	// 1. Start session
	var startResp startSessionResp
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/start", token, map[string]any{
		"device_id":       "pixel-9-pro",
		"device_model":    "Pixel 9 Pro",
		"android_version": "15",
	}, http.StatusOK, &startResp)

	evStart := waitForWirelessEvent(t, events, "start")
	if evStart.State != "syncing" || evStart.SessionID != startResp.SessionID || evStart.DeviceID != "pixel-9-pro" || evStart.DeviceModel != "Pixel 9 Pro" {
		t.Fatalf("unexpected start event: %+v", evStart)
	}
	if evStart.UpdatedAt.IsZero() {
		t.Fatalf("expected non-zero updated_at on start event")
	}

	// 2. Manifest
	fileA := makeDeterministicPayload(32*1024, 7)
	fileB := []byte("wireless sync note payload")
	var manResp manifestResp
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startResp.SessionID+"/manifest", token, map[string]any{
		"files": []map[string]any{
			{"path": "DCIM/wireless_a.bin", "size": len(fileA), "mtime_ns": 1000, "mode": "0644"},
			{"path": "Documents/wireless_b.txt", "size": len(fileB), "mtime_ns": 2000, "mode": "0644"},
		},
	}, http.StatusOK, &manResp)

	evManifest := waitForWirelessEvent(t, events, "manifest")
	if evManifest.State != "syncing" || evManifest.FilesTotal != 2 || evManifest.FilesDone != 0 {
		t.Fatalf("unexpected manifest event: %+v", evManifest)
	}

	// Verify late-joining SSE client immediately receives the active syncing state.
	lateEvents, stopLate := startSSECollector(t, ts.URL+"/api/v1/events", token)
	defer stopLate()
	lateState := waitForWirelessEvent(t, lateEvents, "manifest")
	if lateState.State != "syncing" || lateState.SessionID != startResp.SessionID || lateState.FilesTotal != 2 {
		t.Fatalf("unexpected late-join wireless_sync state: %+v", lateState)
	}

	// 3. Upload chunks
	chk, err := chunker.New(startResp.Chunker)
	if err != nil {
		t.Fatalf("chunker.New failed: %v", err)
	}
	entryA := uploadFileChunks(t, client, ts.URL, token, chk, "DCIM/wireless_a.bin", 1000, fileA)
	entryB := uploadFileChunks(t, client, ts.URL, token, chk, "Documents/wireless_b.txt", 2000, fileB)

	evChunks := waitForWirelessEvent(t, events, "chunks")
	if evChunks.State != "syncing" || evChunks.ChunksUploaded < 1 || evChunks.BytesUploaded <= 0 {
		t.Fatalf("unexpected chunks event: %+v", evChunks)
	}

	// 4. Record files
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startResp.SessionID+"/files", token, map[string]any{
		"files": []repo.FileEntry{entryA, entryB},
	}, http.StatusOK, nil)

	evFiles := waitForWirelessEvent(t, events, "files")
	if evFiles.State != "syncing" || evFiles.FilesDone != 2 || evFiles.FilesTotal != 2 {
		t.Fatalf("unexpected files event: %+v", evFiles)
	}

	// 5. Upload structured dataset
	contactsPayload := []byte(`[{"id":"1","display_name":"Ada","phones":["+1234567890"],"emails":[]}]`)
	doRawReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startResp.SessionID+"/structured/contacts", token, "application/json", contactsPayload, http.StatusOK)

	evStructured := waitForWirelessEvent(t, events, "structured")
	if evStructured.State != "syncing" || evStructured.BytesUploaded < int64(len(fileA)+len(fileB)+len(contactsPayload)) {
		t.Fatalf("unexpected structured event: %+v", evStructured)
	}

	// 6. Commit session
	var snap repo.Snapshot
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startResp.SessionID+"/commit", token, map[string]any{
		"tags": []string{"wireless-test"},
	}, http.StatusOK, &snap)

	evCommit := waitForWirelessEvent(t, events, "committed")
	if evCommit.State != "committed" || evCommit.SnapshotID != snap.ID || evCommit.SessionID != startResp.SessionID {
		t.Fatalf("unexpected commit event: %+v", evCommit)
	}
	if evCommit.FilesDone != 2 || evCommit.FilesTotal != 2 || evCommit.ChunksUploaded < 1 {
		t.Fatalf("unexpected final counters on commit event: %+v", evCommit)
	}
}

func TestExpireStaleSyncAndSessions(t *testing.T) {
	r := openTestRepo(t)
	const token = "sse-stale-token"
	srv := NewServer(r, token)
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	events, stopEvents := startSSECollector(t, ts.URL+"/api/v1/events", token)
	defer stopEvents()

	// Wait until initial handshake completes so subscription is active.
	deadline := time.After(3 * time.Second)
	for subscribed := false; !subscribed; {
		select {
		case frame, ok := <-events:
			if !ok {
				t.Fatalf("SSE stream closed during handshake")
			}
			if frame.Event == "adb_backup" {
				subscribed = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for initial SSE handshake")
		}
	}

	sess, err := srv.sessions.Create("dev-stale", "Pixel", "15", "", nil, 0)
	if err != nil {
		t.Fatalf("sessions.Create failed: %v", err)
	}
	srv.emitWirelessStart(sess)

	evStart := waitForWirelessEvent(t, events, "start")
	if evStart.State != "syncing" {
		t.Fatalf("expected syncing state, got %+v", evStart)
	}

	// Not yet expired: state and session remain intact.
	now := time.Now().UTC()
	srv.expireStaleSyncAndSessions(now.Add(1*time.Minute), 5*time.Minute, 30*time.Minute, 10*time.Minute)
	if _, err := srv.sessions.Get(sess.ID); err != nil {
		t.Fatalf("expected active session to remain before TTL, got err: %v", err)
	}
	srv.wirelessMu.Lock()
	curState := srv.wirelessState.State
	srv.wirelessMu.Unlock()
	if curState != "syncing" {
		t.Fatalf("expected wirelessState to remain syncing before timeout, got %q", curState)
	}

	// Past wireless timeout, before session TTL: wirelessState transitions to interrupted and broadcasts SSE.
	srv.expireStaleSyncAndSessions(now.Add(6*time.Minute), 5*time.Minute, 30*time.Minute, 10*time.Minute)
	evInterrupted := waitForWirelessEvent(t, events, "interrupted")
	if evInterrupted.State != "interrupted" {
		t.Fatalf("expected wirelessState transition to interrupted, got %+v", evInterrupted)
	}
	if _, err := srv.sessions.Get(sess.ID); err != nil {
		t.Fatalf("expected session to still exist before uncommitted TTL, got err: %v", err)
	}

	// Past uncommitted session TTL: session is evicted from memory.
	srv.expireStaleSyncAndSessions(now.Add(35*time.Minute), 5*time.Minute, 30*time.Minute, 10*time.Minute)
	if _, err := srv.sessions.Get(sess.ID); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound after TTL eviction, got: %v", err)
	}
}

func TestSameFileMetadataAndTouchWirelessSync(t *testing.T) {
	// Second-level ADB mtime (*1e9) matches millisecond-level Android mtime (*1e6) in same second.
	adbEntry := repo.FileEntry{Path: "DCIM/a.jpg", Size: 1234, MtimeNs: 1700000000_000_000_000}
	androidItem := manifestItem{Path: "DCIM/a.jpg", Size: 1234, MtimeNs: 1700000000_456_000_000}
	if !sameFileMetadata(adbEntry, androidItem) {
		t.Fatalf("expected second-precision ADB mtime to match millisecond Android mtime in same second")
	}
	diffSec := manifestItem{Path: "DCIM/a.jpg", Size: 1234, MtimeNs: 1700000001_000_000_000}
	if sameFileMetadata(adbEntry, diffSec) {
		t.Fatalf("expected different seconds not to match")
	}
}

type zombieProbeRunner struct {
	mu           sync.Mutex
	disconnected []string
}

func (z *zombieProbeRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 1 && args[0] == "devices" {
		return []byte(strings.Join([]string{
			"List of devices attached",
			"192.168.5.205:41607 device product:P model:M device:D",
			"adb-12345._adb-tls-connect._tcp device product:P model:M device:D",
			"USB123 device product:P model:M device:D",
		}, "\n")), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		if args[1] == "192.168.5.205:41607" {
			return nil, []byte("error: device offline"), errors.New("exit status 1")
		}
		if args[3] == "echo ok" {
			return []byte("ok\n"), nil, nil
		}
		return []byte(""), nil, nil
	}
	if len(args) >= 2 && args[0] == "disconnect" {
		z.mu.Lock()
		z.disconnected = append(z.disconnected, args[1])
		z.mu.Unlock()
		return []byte("disconnected " + args[1]), nil, nil
	}
	if len(args) >= 5 && args[0] == "-s" && args[2] == "pull" {
		if err := os.WriteFile(args[4], []byte("data"), 0o600); err != nil {
			return nil, nil, err
		}
		return []byte("1 file pulled"), nil, nil
	}
	return nil, nil, nil
}

func (z *zombieProbeRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return nil, nil, errors.New("not implemented")
}

func TestHideUnreachableZombieWirelessADB(t *testing.T) {
	r := openTestRepo(t)
	runner := &zombieProbeRunner{}
	srv := NewServerWithOptions(r, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	// Probes 1..3 keep the endpoint visible and never call adb disconnect.
	for i := 1; i < defaultZombieHideThreshold; i++ {
		srv.probeStaleWirelessADB(context.Background(), defaultZombieHideThreshold)
		if srv.isZombieWifiHidden("192.168.5.205:41607") {
			t.Fatalf("expected endpoint not hidden after %d failed probes", i)
		}
	}

	// 4th consecutive failed probe hides the zombie from UI device listings without calling disconnect.
	srv.probeStaleWirelessADB(context.Background(), defaultZombieHideThreshold)
	runner.mu.Lock()
	discCount := len(runner.disconnected)
	runner.mu.Unlock()
	if discCount != 0 {
		t.Fatalf("expected 0 adb disconnect calls, got %v", runner.disconnected)
	}

	payload := srv.currentADBDevicesPayload(context.Background())
	devs, _ := payload["devices"].([]ADBDeviceView)
	for _, d := range devs {
		if d.Serial == "192.168.5.205:41607" {
			t.Fatalf("expected zombie 192.168.5.205:41607 to be hidden from device listing after %d failures, got %+v", defaultZombieHideThreshold, devs)
		}
	}
}

func TestUnverifiedZombieWirelessHiddenOnStartup(t *testing.T) {
	r := openTestRepo(t)
	runner := &zombieProbeRunner{}
	srv := NewServerWithOptions(r, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	// On startup before any probe succeeds, an unreachable wireless endpoint failing GetDeviceInfo
	// must be omitted immediately instead of appearing with an empty Android version.
	payload := srv.currentADBDevicesPayload(context.Background())
	devs, _ := payload["devices"].([]ADBDeviceView)
	var seenTLS, seenUSB bool
	for _, d := range devs {
		if d.Serial == "192.168.5.205:41607" {
			t.Fatalf("expected unverified zombie 192.168.5.205:41607 to be hidden on startup, got %+v", devs)
		}
		if d.Serial == "adb-12345._adb-tls-connect._tcp" {
			seenTLS = true
		}
		if d.Serial == "USB123" {
			seenUSB = true
		}
	}
	if !seenTLS || !seenUSB {
		t.Fatalf("expected healthy TLS and USB devices to remain visible, got %+v", devs)
	}
}

func TestHandleADBBackupCancel(t *testing.T) {
	r := openTestRepo(t)
	srv := NewServer(r, "")
	defer srv.Close()

	canceled := false
	srv.adbMu.Lock()
	srv.adbState = ADBBackupState{State: "running", Phase: "scan"}
	srv.adbCancel = func() { canceled = true }
	srv.adbMu.Unlock()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	var resp ADBBackupState
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/adb/backup/cancel", "", nil, http.StatusOK, &resp)
	if !canceled {
		t.Fatal("expected handleADBBackupCancel to invoke adbCancel")
	}
	if resp.Phase != "canceling" {
		t.Fatalf("expected phase canceling, got %q", resp.Phase)
	}
}

func TestWirelessCommitInheritsSandboxFilesFromBaseline(t *testing.T) {
	r := openTestRepo(t)
	sm := NewSessionManager()

	baseline := map[string]repo.FileEntry{
		"DCIM/a.jpg":                        {Path: "DCIM/a.jpg", Size: 100},
		"Android/data/com.app/files/db.bin": {Path: "Android/data/com.app/files/db.bin", Size: 5000, Chunks: []string{"c1"}},
		"Android/obb/com.game/main.obb":     {Path: "Android/obb/com.game/main.obb", Size: 9000, Chunks: []string{"c2"}},
	}
	sess, err := sm.Create("dev-1", "Pixel", "15", "base-snap", baseline, 0)
	if err != nil {
		t.Fatalf("Create session failed: %v", err)
	}
	sess.Files["DCIM/a.jpg"] = baseline["DCIM/a.jpg"]
	sess.Unchanged["DCIM/a.jpg"] = true

	snap, err := sess.Commit(r, []string{"android-companion"})
	if err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if len(snap.Files) != 3 {
		t.Fatalf("expected 3 files (1 wireless + 2 inherited sandbox), got %d (%+v)", len(snap.Files), snap.Files)
	}
	if snap.Stats.TotalFiles != 3 || snap.Stats.UnchangedFiles != 3 || snap.Stats.TotalBytes != 14100 {
		t.Fatalf("unexpected stats after sandbox inheritance: %+v", snap.Stats)
	}
}

type excludesBackupRunner struct{}

func (e *excludesBackupRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 1 && args[0] == "devices" {
		return []byte("List of devices attached\nUSB1\tdevice product:P model:M device:D\n"), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		cmd := args[3]
		if strings.Contains(cmd, "excludes.json") {
			return []byte(`{"excludes":["Download/skip_me"],"updated_at":1700000000}`), nil, nil
		}
		if strings.Contains(cmd, "find ") {
			return []byte(strings.Join([]string{
				"4 1700000100 660 /sdcard/Download/skip_me/a.bin",
				"4 1700000100 660 /sdcard/DCIM/keep.jpg",
				"__DS_SCAN_EOF__:0",
			}, "\n") + "\n"), nil, nil
		}
		if strings.Contains(cmd, "getprop") {
			return []byte("[ro.serialno]: [USB1]\n[ro.product.model]: [M]\n"), nil, nil
		}
		return []byte(""), nil, nil
	}
	if len(args) >= 5 && args[0] == "-s" && args[2] == "pull" {
		if err := os.WriteFile(args[4], []byte("data"), 0o600); err != nil {
			return nil, nil, err
		}
		return []byte("1 file pulled"), nil, nil
	}
	return nil, nil, nil
}

func (e *excludesBackupRunner) Stream(_ context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(strings.NewReader("__DS_OK__\ndata")), func() ([]byte, error) { return nil, nil }, nil
}

func TestHandleADBBackupUsesCompanionExcludesWhenOmitted(t *testing.T) {
	r := openTestRepo(t)
	srv := NewServerWithOptions(
		r,
		"",
		WithDataDir(t.TempDir()),
		WithADBClient(adb.NewClientWithRunner(&excludesBackupRunner{})),
	)
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	var job ADBBackupState
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/adb/backup", "", map[string]any{
		"include_companion": false,
		"include_apps":      false,
	}, http.StatusAccepted, &job)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		doJSONReq(t, ts.Client(), http.MethodGet, ts.URL+"/api/v1/adb/backup/status", "", nil, http.StatusOK, &job)
		if job.State == "succeeded" || job.State == "failed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if job.State != "succeeded" || job.Snapshot == nil {
		t.Fatalf("expected backup to succeed, got %+v", job)
	}
	if len(job.Snapshot.Files) != 0 {
		t.Fatalf("expected ADBBackupState.Snapshot summary to omit Files, got %d", len(job.Snapshot.Files))
	}
	persisted, err := r.GetSnapshot(job.Snapshot.ID)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if len(persisted.Files) != 1 || persisted.Files[0].Path != "DCIM/keep.jpg" {
		t.Fatalf("expected Download/skip_me/a.bin to be excluded by companion excludes.json, got %+v", persisted.Files)
	}
}

func TestServerExcludesSyncServerNewerThanDevice(t *testing.T) {
	r := openTestRepo(t)
	dataDir := t.TempDir()
	srv := NewServerWithOptions(
		r,
		"",
		WithDataDir(dataDir),
		WithADBClient(adb.NewClientWithRunner(&excludesBackupRunner{})),
	)
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Save newer exclude rules on the server (updated_at > device's 1700000000).
	var putResp map[string]any
	doJSONReq(t, ts.Client(), http.MethodPut, ts.URL+"/api/v1/adb/excludes", "", map[string]any{
		"excludes":   []string{"DCIM/keep.jpg"},
		"updated_at": 1800000000,
	}, http.StatusOK, &putResp)

	// Trigger backup without excludes; server's newer data/excludes.json must win over device's older excludes.json.
	var job ADBBackupState
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/adb/backup", "", map[string]any{
		"include_companion": false,
		"include_apps":      false,
	}, http.StatusAccepted, &job)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		doJSONReq(t, ts.Client(), http.MethodGet, ts.URL+"/api/v1/adb/backup/status", "", nil, http.StatusOK, &job)
		if job.State == "succeeded" || job.State == "failed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if job.State != "succeeded" || job.Snapshot == nil {
		t.Fatalf("expected backup to succeed, got %+v", job)
	}
	persisted, err := r.GetSnapshot(job.Snapshot.ID)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if len(persisted.Files) != 1 || persisted.Files[0].Path != "Download/skip_me/a.bin" {
		t.Fatalf("expected newer server excludes.json to exclude DCIM/keep.jpg, got %+v", persisted.Files)
	}
}

type multiWifiSamePhoneRunner struct{}

func (m *multiWifiSamePhoneRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 1 && args[0] == "devices" {
		return []byte(strings.Join([]string{
			"List of devices attached",
			"192.168.5.205:38265\tdevice product:PGEM10 model:PGEM10 device:OP528BL1",
			"adb-c8dd2c1c-sGLHjH._adb-tls-connect._tcp\tdevice product:PGEM10 model:PGEM10 device:OP528BL1",
		}, "\n")), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		cmd := args[3]
		if strings.Contains(cmd, "getprop") {
			sep := "\n__DS_SEP__\n"
			return []byte(strings.Join([]string{
				"OPPO", "PGEM10", "OPPO Find X6 Pro", "OPPO Find X6 Pro",
				"14", "34", "fp", "c8dd2c1c", "c8dd2c1c",
			}, sep)), nil, nil
		}
		if strings.Contains(cmd, "find ") {
			return []byte("4 1700000100 660 /sdcard/DCIM/keep.jpg\n__DS_SCAN_EOF__:0\n"), nil, nil
		}
		return []byte(""), nil, nil
	}
	if len(args) >= 5 && args[0] == "-s" && args[2] == "pull" {
		if err := os.WriteFile(args[4], []byte("data"), 0o600); err != nil {
			return nil, nil, err
		}
		return []byte("1 file pulled"), nil, nil
	}
	return nil, nil, nil
}

func (m *multiWifiSamePhoneRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(strings.NewReader("__DS_OK__\ndata")), func() ([]byte, error) { return nil, nil }, nil
}

func TestHandleADBBackupResolvesSamePhoneMultipleWifiTransports(t *testing.T) {
	r := openTestRepo(t)
	srv := NewServerWithOptions(
		r,
		"",
		WithDataDir(t.TempDir()),
		WithADBClient(adb.NewClientWithRunner(&multiWifiSamePhoneRunner{})),
	)
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	var job ADBBackupState
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/adb/backup", "", map[string]any{
		"include_companion": false,
		"include_apps":      false,
	}, http.StatusAccepted, &job)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		doJSONReq(t, ts.Client(), http.MethodGet, ts.URL+"/api/v1/adb/backup/status", "", nil, http.StatusOK, &job)
		if job.State == "succeeded" || job.State == "failed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if job.State != "succeeded" || job.Snapshot == nil {
		t.Fatalf("expected backup to succeed across duplicate Wi-Fi transports of same phone, got %+v", job)
	}
	if job.Serial != "192.168.5.205:38265" {
		t.Fatalf("expected host:port serial to be preferred over mDNS _adb-tls-connect._tcp, got %q", job.Serial)
	}
}

func TestCloseSSEUnblocksHTTPServerShutdown(t *testing.T) {
	r := openTestRepo(t)
	srv := NewServer(r, "")
	defer srv.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen failed: %v", err)
	}
	httpSrv := &http.Server{Handler: srv.Handler()}
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- httpSrv.Serve(ln)
	}()

	events, stopSSE := startSSECollector(t, "http://"+ln.Addr().String()+"/api/v1/events", "")
	defer stopSSE()

	deadline := time.After(3 * time.Second)
	for subscribed := false; !subscribed; {
		select {
		case frame, ok := <-events:
			if !ok {
				t.Fatal("SSE stream closed during handshake")
			}
			if frame.Event == "adb_backup" {
				subscribed = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for initial SSE handshake")
		}
	}

	start := time.Now()
	srv.CloseSSE()
	shutCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutCtx); err != nil {
		t.Fatalf("http.Server.Shutdown hung or failed after CloseSSE: %v", err)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("expected Shutdown to unblock immediately (<1s) after CloseSSE, took %v", elapsed)
	}
	if err := <-serveErrCh; !errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("expected http.ErrServerClosed, got %v", err)
	}
}

type singleWifiProbeRunner struct {
	probeOK bool
}

func (s *singleWifiProbeRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 1 && args[0] == "devices" {
		return []byte("List of devices attached\n192.168.5.205:41607\tdevice product:P model:M device:D\n"), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" && args[3] == "echo ok" {
		if !s.probeOK {
			return nil, []byte("error: device offline"), errors.New("exit status 1")
		}
		return []byte("ok\n"), nil, nil
	}
	if len(args) >= 5 && args[0] == "-s" && args[2] == "pull" {
		if err := os.WriteFile(args[4], []byte("data"), 0o600); err != nil {
			return nil, nil, err
		}
		return []byte("1 file pulled"), nil, nil
	}
	return nil, nil, nil
}

func (s *singleWifiProbeRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return nil, nil, errors.New("not implemented")
}

func TestResolveAutoBackupSerialProbesSingleWirelessDevice(t *testing.T) {
	r := openTestRepo(t)

	failingRunner := &singleWifiProbeRunner{probeOK: false}
	srvFail := NewServerWithOptions(r, "", WithADBClient(adb.NewClientWithRunner(failingRunner)))
	defer srvFail.Close()

	if got := srvFail.resolveAutoBackupSerial(context.Background(), adb.NewClientWithRunner(failingRunner)); got != "" {
		t.Fatalf("expected empty serial when single wireless device fails probe, got %q", got)
	}

	okRunner := &singleWifiProbeRunner{probeOK: true}
	srvOK := NewServerWithOptions(r, "", WithADBClient(adb.NewClientWithRunner(okRunner)))
	defer srvOK.Close()

	if got := srvOK.resolveAutoBackupSerial(context.Background(), adb.NewClientWithRunner(okRunner)); got != "192.168.5.205:41607" {
		t.Fatalf("expected 192.168.5.205:41607 when single wireless device passes probe, got %q", got)
	}
}

type deviceExcludesFailRunner struct{}

func (d *deviceExcludesFailRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 1 && args[0] == "devices" {
		return []byte("List of devices attached\nUSB1\tdevice product:P model:M device:D\n"), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		cmd := args[3]
		if strings.Contains(cmd, "excludes.json") {
			return nil, []byte("device read failed"), errors.New("exit status 1")
		}
		if strings.Contains(cmd, "find ") {
			return []byte(strings.Join([]string{
				"4 1700000100 660 /sdcard/Download/custom_skip/a.bin",
				"4 1700000100 660 /sdcard/DCIM/keep.jpg",
				"__DS_SCAN_EOF__:0",
			}, "\n") + "\n"), nil, nil
		}
		if strings.Contains(cmd, "getprop") {
			return []byte("[ro.serialno]: [USB1]\n[ro.product.model]: [M]\n"), nil, nil
		}
		return []byte(""), nil, nil
	}
	if len(args) >= 5 && args[0] == "-s" && args[2] == "pull" {
		if err := os.WriteFile(args[4], []byte("data"), 0o600); err != nil {
			return nil, nil, err
		}
		return []byte("1 file pulled"), nil, nil
	}
	return nil, nil, nil
}

func (d *deviceExcludesFailRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(strings.NewReader("__DS_OK__\ndata")), func() ([]byte, error) { return nil, nil }, nil
}

func TestHandleADBBackupRetainsServerExcludesOnDeviceReadFailure(t *testing.T) {
	r := openTestRepo(t)
	srv := NewServerWithOptions(
		r,
		"",
		WithDataDir(t.TempDir()),
		WithADBClient(adb.NewClientWithRunner(&deviceExcludesFailRunner{})),
	)
	defer srv.Close()

	if err := srv.writeServerExcludes(adb.CompanionExcludesConfig{
		Excludes:  []string{"Download/custom_skip"},
		UpdatedAt: 1700000000,
	}); err != nil {
		t.Fatalf("writeServerExcludes failed: %v", err)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	var job ADBBackupState
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/adb/backup", "", map[string]any{
		"include_companion": false,
		"include_apps":      false,
	}, http.StatusAccepted, &job)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		doJSONReq(t, ts.Client(), http.MethodGet, ts.URL+"/api/v1/adb/backup/status", "", nil, http.StatusOK, &job)
		if job.State == "succeeded" || job.State == "failed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if job.State != "succeeded" || job.Snapshot == nil {
		t.Fatalf("expected backup to succeed, got %+v", job)
	}
	persisted, err := r.GetSnapshot(job.Snapshot.ID)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if len(persisted.Files) != 1 || persisted.Files[0].Path != "DCIM/keep.jpg" {
		t.Fatalf("expected server excludes.json to exclude Download/custom_skip/a.bin even when device excludes read fails, got %+v", persisted.Files)
	}
}

type countProbeRunner struct {
	mu           sync.Mutex
	getpropCount int
	echoOKCount  int
}

func (c *countProbeRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 1 && args[0] == "devices" {
		return []byte("List of devices attached\nadb-12345._adb-tls-connect._tcp\tdevice product:P model:PGEM10 device:D\n"), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		c.mu.Lock()
		defer c.mu.Unlock()
		if args[3] == "echo ok" {
			c.echoOKCount++
			return []byte("ok\n"), nil, nil
		}
		if strings.Contains(args[3], "getprop") {
			c.getpropCount++
			sep := "\n__DS_SEP__\n"
			return []byte(strings.Join([]string{
				"OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro",
				"14", "34", "fp", "12345", "12345",
			}, sep)), nil, nil
		}
	}
	if len(args) >= 5 && args[0] == "-s" && args[2] == "pull" {
		if err := os.WriteFile(args[4], []byte("data"), 0o600); err != nil {
			return nil, nil, err
		}
		return []byte("1 file pulled"), nil, nil
	}
	return nil, nil, nil
}

func (c *countProbeRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return nil, nil, errors.New("not implemented")
}

func TestADBDeviceWatcherAvoidsDoubleProbing(t *testing.T) {
	r := openTestRepo(t)
	runner := &countProbeRunner{}
	srv := NewServerWithOptions(r, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	// First tick: unverified wireless device uses GetDeviceInfo once (no echo ok).
	_ = srv.buildADBDevicesPayload(context.Background(), true)
	runner.mu.Lock()
	g1, e1 := runner.getpropCount, runner.echoOKCount
	runner.mu.Unlock()
	if g1 != 1 || e1 != 0 {
		t.Fatalf("expected first tick to run getprop=1 and echo=0, got getprop=%d echo=%d", g1, e1)
	}

	// Second tick: verified wireless device uses ProbeDevice once (no extra getprop).
	_ = srv.buildADBDevicesPayload(context.Background(), true)
	runner.mu.Lock()
	g2, e2 := runner.getpropCount, runner.echoOKCount
	runner.mu.Unlock()
	if g2 != 1 || e2 != 1 {
		t.Fatalf("expected second tick to run getprop=1 (unchanged) and echo=1, got getprop=%d echo=%d", g2, e2)
	}
}

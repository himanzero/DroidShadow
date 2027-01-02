package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/repo"
	"droidshadow/server/internal/tlsauth"
	"lukechampine.com/blake3"
)

type hybridFakeRunner struct {
	mu               sync.Mutex
	serial           string
	hwSerial         string
	model            string
	companionPresent bool
	scopedDataFiles  map[string][]byte
	fullSDCardFiles  map[string][]byte
	failScopedScan   bool

	onHybridTrigger func(hybridSessionID string)
	triggeredHybrid []string
	triggeredLegacy []string
	ranFullScan     bool
	ranScopedScan   bool
}

func (r *hybridFakeRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 2 && args[0] == "devices" {
		return []byte("List of devices attached\n" + r.serial + "\tdevice product:test model:" + r.model + " device:test\n"), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "pull" {
		remotePath := args[3]
		localPath := args[4]
		rel := strings.TrimPrefix(remotePath, "/sdcard/")
		r.mu.Lock()
		data, ok := r.scopedDataFiles[rel]
		if !ok {
			data, ok = r.fullSDCardFiles[rel]
		}
		r.mu.Unlock()
		if !ok {
			return nil, []byte("remote object does not exist"), errors.New("exit status 1")
		}
		if err := os.WriteFile(localPath, data, 0o600); err != nil {
			return nil, nil, err
		}
		return []byte("1 file pulled"), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "reverse" {
		return []byte("8765"), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		cmd := strings.Join(args[3:], " ")
		switch {
		case strings.TrimSpace(cmd) == "echo ok":
			return []byte("ok\n"), nil, nil
		case strings.Contains(cmd, "getprop ro.serialno"):
			vals := []string{
				"OPPO",
				r.model,
				"OPPO Find X6 Pro",
				"OPPO Find X6 Pro",
				"14",
				"34",
				"test/fp",
				r.hwSerial,
				r.hwSerial,
			}
			return []byte(strings.Join(vals, "\n__DS_SEP__\n") + "\n"), nil, nil
		case strings.HasPrefix(cmd, "pm path ") && strings.Contains(cmd, "com.droidshadow.companion"):
			if r.companionPresent {
				return []byte("package:/data/app/com.droidshadow.companion/base.apk\n"), nil, nil
			}
			return nil, nil, errors.New("exit status 1")
		case strings.Contains(cmd, "ACTION_HYBRID_SYNC"):
			re := regexp.MustCompile(`--es hybrid_session_id '([^']+)'`)
			m := re.FindStringSubmatch(cmd)
			sid := ""
			if len(m) == 2 {
				sid = m[1]
			}
			r.mu.Lock()
			r.triggeredHybrid = append(r.triggeredHybrid, cmd)
			cb := r.onHybridTrigger
			r.mu.Unlock()
			if cb != nil && sid != "" {
				go cb(sid)
			}
			return []byte("Starting: Intent { act=com.droidshadow.companion.ACTION_HYBRID_SYNC }"), nil, nil
		case strings.Contains(cmd, "ACTION_SYNC_NOW"):
			r.mu.Lock()
			r.triggeredLegacy = append(r.triggeredLegacy, cmd)
			r.mu.Unlock()
			return []byte("Starting: Intent { act=com.droidshadow.companion.ACTION_SYNC_NOW }"), nil, nil
		case strings.Contains(cmd, "excludes.json") || strings.Contains(cmd, "adb_prefs.json"):
			return nil, nil, errors.New("exit status 1")
		case strings.Contains(cmd, "/sdcard/Android/data"):
			r.mu.Lock()
			r.ranScopedScan = true
			fail := r.failScopedScan
			files := r.scopedDataFiles
			r.mu.Unlock()
			if fail {
				return nil, []byte("error: device offline"), errors.New("exit status 1")
			}
			var sb strings.Builder
			for rel, data := range files {
				if strings.HasPrefix(rel, "Android/data/") {
					sb.WriteString(strings.Join([]string{
						itoa(len(data)), "1700000200", "644", "/sdcard/Android/data/./" + strings.TrimPrefix(rel, "Android/data/"),
					}, " ") + "\n")
				}
			}
			sb.WriteString("__DS_SCAN_EOF__:0\n")
			return []byte(sb.String()), nil, nil
		case strings.Contains(cmd, "/sdcard/Android/obb"):
			return []byte("__DS_SCAN_EOF__:0\n"), nil, nil
		case strings.Contains(cmd, "find '/sdcard/.'"):
			r.mu.Lock()
			r.ranFullScan = true
			files := r.fullSDCardFiles
			r.mu.Unlock()
			var sb strings.Builder
			for rel, data := range files {
				sb.WriteString(strings.Join([]string{
					itoa(len(data)), "1700000200", "644", "/sdcard/./" + rel,
				}, " ") + "\n")
			}
			sb.WriteString("__DS_SCAN_EOF__:0\n")
			return []byte(sb.String()), nil, nil
		case strings.HasPrefix(cmd, "pm list packages"):
			return []byte("package:com.example.app versionCode:12 installer=com.android.vending\n"), nil, nil
		}
	}
	return nil, nil, nil
}

func (r *hybridFakeRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	if len(args) >= 4 && args[0] == "-s" && args[2] == "exec-out" {
		// Extract the path argument at end of framed sh -c command.
		cmd := args[len(args)-1]
		var targetData []byte
		r.mu.Lock()
		for rel, data := range r.fullSDCardFiles {
			if strings.Contains(cmd, "/sdcard/"+rel) {
				targetData = data
				break
			}
		}
		r.mu.Unlock()
		if targetData != nil {
			buf := append([]byte("__DS_OK__\n"), targetData...)
			return io.NopCloser(bytes.NewReader(buf)), func() ([]byte, error) { return nil, nil }, nil
		}
		return io.NopCloser(strings.NewReader("__DS_ERR__:not found\n")), func() ([]byte, error) { return nil, errors.New("exit status 1") }, nil
	}
	return io.NopCloser(strings.NewReader("")), func() ([]byte, error) { return nil, nil }, nil
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func issueMTLSClient(t *testing.T, mgr *tlsauth.Manager, deviceID, deviceName string) *http.Client {
	t.Helper()
	pairSess := mgr.StartPairing(8766)
	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	spkiDER, err := x509.MarshalPKIXPublicKey(&clientKey.PublicKey)
	if err != nil {
		t.Fatalf("MarshalPKIXPublicKey: %v", err)
	}
	exch, err := mgr.ExchangePairing(pairSess.PairingToken, deviceID, deviceName, spkiDER)
	if err != nil {
		t.Fatalf("ExchangePairing(%s): %v", deviceID, err)
	}
	blk, _ := pem.Decode([]byte(exch.ClientCertPEM))
	if blk == nil {
		t.Fatalf("decode client cert PEM")
	}
	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM([]byte(exch.CACertPEM)) {
		t.Fatalf("append CA PEM")
	}
	return &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs: caPool,
				Certificates: []tls.Certificate{{
					Certificate: [][]byte{blk.Bytes},
					PrivateKey:  clientKey,
				}},
			},
		},
	}
}

func waitBackupDone(t *testing.T, httpURL string) ADBBackupState {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(httpURL + "/api/v1/adb/backup/status")
		if err != nil {
			t.Fatalf("GET backup status: %v", err)
		}
		var st ADBBackupState
		_ = json.NewDecoder(resp.Body).Decode(&st)
		_ = resp.Body.Close()
		if st.State == "succeeded" || st.State == "failed" {
			return st
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for backup to finish")
	return ADBBackupState{}
}

func TestHybridWirelessSyncEndToEndAndSecurityBoundaries(t *testing.T) {
	r := openTestRepo(t)
	mgr, err := tlsauth.NewManager(filepath.Join(t.TempDir(), "tls"))
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// Simulate a device that QR-paired BEFORE binding hardware_device_id (slug CN != HW999),
	// plus a second paired device used to verify cert pinning rejection.
	mtlsClientA := issueMTLSClient(t, mgr, "oppo-find-x6-pro-abc123", "OPPO Find X6 Pro")
	mtlsClientB := issueMTLSClient(t, mgr, "pixel-9-pro-def456", "Pixel 9 Pro")

	photoBytes := []byte("fake-jpeg-photo-payload-for-hybrid-mtls")
	photoHashArr := blake3.Sum256(photoBytes)
	photoHash := hex.EncodeToString(photoHashArr[:])
	sandboxBytes := []byte(`{"level":42,"saved_by":"phase_b_scoped_adb"}`)

	runner := &hybridFakeRunner{
		serial:           "192.168.1.50:40222",
		hwSerial:         "HW999",
		model:            "PGEM10",
		companionPresent: true,
		scopedDataFiles: map[string][]byte{
			"Android/data/com.game/files/save.json": sandboxBytes,
		},
	}

	srv := NewServerWithOptions(r, "", WithTLSAuth(mgr, 8766), WithADBClient(adb.NewClientWithRunner(runner)))
	srv.hybridHandshakeTimeout = 2 * time.Second
	srv.hybridInactivityTimeout = 2 * time.Second
	defer srv.Close()

	httpTS := httptest.NewServer(srv.Handler())
	defer httpTS.Close()

	tlsTS := httptest.NewUnstartedServer(srv.Handler())
	tlsTS.TLS = mgr.TLSConfig()
	tlsTS.StartTLS()
	defer tlsTS.Close()

	var secErrMu sync.Mutex
	var secErrors []string
	recordSecErr := func(msg string) {
		secErrMu.Lock()
		secErrors = append(secErrors, msg)
		secErrMu.Unlock()
	}

	runner.onHybridTrigger = func(sid string) {
		// 1. Plaintext HTTP /hybrid/ack must be rejected (401 mtls_required).
		ackPayload, _ := json.Marshal(map[string]any{"device_id": "HW999"})
		plainResp, err := http.Post(httpTS.URL+"/api/v1/sessions/"+sid+"/hybrid/ack", "application/json", bytes.NewReader(ackPayload))
		if err != nil {
			recordSecErr("plain ack request failed: " + err.Error())
			return
		}
		_ = plainResp.Body.Close()
		if plainResp.StatusCode != http.StatusUnauthorized {
			recordSecErr("expected 401 on plaintext /hybrid/ack")
		}

		// 2. Wrong hardware device_id over mTLS must be rejected (403).
		wrongDevPayload, _ := json.Marshal(map[string]any{"device_id": "WRONG_SERIAL"})
		wrongDevResp, err := mtlsClientA.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/hybrid/ack", "application/json", bytes.NewReader(wrongDevPayload))
		if err != nil {
			recordSecErr("wrong device ack failed: " + err.Error())
			return
		}
		_ = wrongDevResp.Body.Close()
		if wrongDevResp.StatusCode != http.StatusForbidden {
			recordSecErr("expected 403 on mismatched device_id /hybrid/ack")
		}

		// 3. Valid mTLS /hybrid/ack pins mtlsClientA cert and returns excludes.
		ackResp, err := mtlsClientA.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/hybrid/ack", "application/json", bytes.NewReader(ackPayload))
		if err != nil {
			recordSecErr("valid ack failed: " + err.Error())
			return
		}
		var ack hybridAckResp
		_ = json.NewDecoder(ackResp.Body).Decode(&ack)
		_ = ackResp.Body.Close()
		if ackResp.StatusCode != http.StatusOK || ack.SessionID != sid {
			recordSecErr("expected 200 on valid /hybrid/ack")
			return
		}

		// 4. Different paired mTLS cert (mtlsClientB) attempting to mutate pinned hybrid session must get 403.
		manBody, _ := json.Marshal(map[string]any{
			"files": []map[string]any{
				{"path": "DCIM/photo.jpg", "size": len(photoBytes), "mtime_ns": 1700000100000000000, "mode": "0644"},
				{"path": "Android/data/com.rogue/file.txt", "size": 10, "mtime_ns": 1700000100000000000, "mode": "0644"},
			},
		})
		rogueResp, err := mtlsClientB.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/manifest", "application/json", bytes.NewReader(manBody))
		if err == nil {
			_ = rogueResp.Body.Close()
			if rogueResp.StatusCode != http.StatusForbidden {
				recordSecErr("expected 403 for non-pinned cert on /manifest")
			}
		}

		// 5. Pinned cert sends manifest -> server filters out Android/data/ automatically.
		manResp, err := mtlsClientA.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/manifest", "application/json", bytes.NewReader(manBody))
		if err != nil {
			recordSecErr("manifest failed: " + err.Error())
			return
		}
		var man manifestResp
		_ = json.NewDecoder(manResp.Body).Decode(&man)
		_ = manResp.Body.Close()
		if manResp.StatusCode != http.StatusOK || len(man.NeedUpload) != 1 || man.NeedUpload[0] != "DCIM/photo.jpg" {
			recordSecErr("expected manifest to filter Android/data and return only DCIM/photo.jpg")
		}

		// 6. Upload chunk + register file over mTLS.
		putReq, _ := http.NewRequest(http.MethodPut, tlsTS.URL+"/api/v1/chunks/"+photoHash, bytes.NewReader(photoBytes))
		putResp, err := mtlsClientA.Do(putReq)
		if err != nil {
			recordSecErr("chunk put failed: " + err.Error())
			return
		}
		_ = putResp.Body.Close()
		if putResp.StatusCode != http.StatusOK {
			recordSecErr("expected 200 on chunk put")
		}

		// Direct sandbox path registration on /files must be rejected (400).
		badFilesBody, _ := json.Marshal(map[string]any{
			"files": []repo.FileEntry{{
				Path:    "Android/data/com.rogue/file.txt",
				Size:    int64(len(photoBytes)),
				MtimeNs: 1700000100000000000,
				Mode:    "0644",
				Chunks:  []string{photoHash},
			}},
		})
		badFilesResp, err := mtlsClientA.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/files", "application/json", bytes.NewReader(badFilesBody))
		if err == nil {
			_ = badFilesResp.Body.Close()
			if badFilesResp.StatusCode != http.StatusBadRequest {
				recordSecErr("expected 400 rejecting Android/data path in /files")
			}
		}

		filesBody, _ := json.Marshal(map[string]any{
			"files": []repo.FileEntry{{
				Path:    "DCIM/photo.jpg",
				Size:    int64(len(photoBytes)),
				MtimeNs: 1700000100000000000,
				Mode:    "0644",
				Chunks:  []string{photoHash},
			}},
		})
		filesResp, err := mtlsClientA.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/files", "application/json", bytes.NewReader(filesBody))
		if err != nil {
			recordSecErr("files failed: " + err.Error())
			return
		}
		_ = filesResp.Body.Close()
		if filesResp.StatusCode != http.StatusOK {
			recordSecErr("expected 200 on /files")
		}

		// 7. Upload structured personal dataset over mTLS; ADB-owned kinds must be rejected (400).
		for _, adbOwned := range []string{"device_info", "installed_apps"} {
			badStructResp, err := mtlsClientA.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/structured/"+adbOwned, "application/json", strings.NewReader(`{}`))
			if err == nil {
				_ = badStructResp.Body.Close()
				if badStructResp.StatusCode != http.StatusBadRequest {
					recordSecErr("expected 400 rejecting ADB-owned structured dataset " + adbOwned)
				}
			}
		}

		contactsResp, err := mtlsClientA.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/structured/contacts", "application/json", strings.NewReader(`[{"id":"1","display_name":"Alice"}]`))
		if err != nil {
			recordSecErr("structured contacts failed: " + err.Error())
			return
		}
		_ = contactsResp.Body.Close()
		if contactsResp.StatusCode != http.StatusOK {
			recordSecErr("expected 200 on structured/contacts")
		}

		// 8. Calling /commit directly on a managed hybrid session must be rejected (409).
		commitResp, err := mtlsClientA.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/commit", "application/json", strings.NewReader(`{}`))
		if err == nil {
			_ = commitResp.Body.Close()
			if commitResp.StatusCode != http.StatusConflict {
				recordSecErr("expected 409 rejecting /commit on managed hybrid session")
			}
		}

		// 9. Signal /hybrid/complete with 1 Phase A warning.
		compBody, _ := json.Marshal(map[string]any{
			"warnings":      []string{"skipped unreadable transient file"},
			"skipped_files": 1,
		})
		compResp, err := mtlsClientA.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/hybrid/complete", "application/json", bytes.NewReader(compBody))
		if err != nil {
			recordSecErr("hybrid complete failed: " + err.Error())
			return
		}
		_ = compResp.Body.Close()
		if compResp.StatusCode != http.StatusOK {
			recordSecErr("expected 200 on /hybrid/complete")
		}
	}

	// Start wireless ADB backup.
	startResp, err := http.Post(httpTS.URL+"/api/v1/adb/backup", "application/json", strings.NewReader(`{"serial":"192.168.1.50:40222"}`))
	if err != nil {
		t.Fatalf("POST /api/v1/adb/backup: %v", err)
	}
	_ = startResp.Body.Close()
	if startResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", startResp.StatusCode)
	}

	finalState := waitBackupDone(t, httpTS.URL)
	secErrMu.Lock()
	defer secErrMu.Unlock()
	if len(secErrors) > 0 {
		t.Fatalf("security/protocol assertions failed: %v", secErrors)
	}
	if finalState.State != "succeeded" {
		t.Fatalf("expected succeeded, got %+v", finalState)
	}
	if finalState.TransportMode != "hybrid" {
		t.Fatalf("expected transport_mode=hybrid, got %q", finalState.TransportMode)
	}
	if finalState.SkippedFiles != 1 || len(finalState.Warnings) == 0 {
		t.Fatalf("expected Phase A warning & skipped_files=1 preserved, got %+v", finalState)
	}

	runner.mu.Lock()
	ranFull := runner.ranFullScan
	ranScoped := runner.ranScopedScan
	legacyCalls := len(runner.triggeredLegacy)
	runner.mu.Unlock()
	if ranFull {
		t.Fatalf("hybrid backup should NOT run full /sdcard ADB scan")
	}
	if !ranScoped {
		t.Fatalf("hybrid backup MUST run scoped Android/data|obb ADB scan")
	}
	if legacyCalls != 0 {
		t.Fatalf("hybrid backup should NOT fire legacy post-ADB ACTION_SYNC_NOW, got %d", legacyCalls)
	}

	// Verify exactly ONE atomic snapshot exists containing BOTH Phase A and Phase B assets.
	ids, err := r.ListSnapshotIDs()
	if err != nil || len(ids) != 1 {
		t.Fatalf("expected exactly 1 atomic snapshot, got ids=%v err=%v", ids, err)
	}
	snap, err := r.GetSnapshot(ids[0])
	if err != nil {
		t.Fatalf("GetSnapshot: %v", err)
	}
	if snap.Source != "adb" || len(snap.Tags) != 1 || snap.Tags[0] != "hybrid-wireless" {
		t.Fatalf("unexpected source/tags: source=%q tags=%v", snap.Source, snap.Tags)
	}
	fileMap := make(map[string]repo.FileEntry, len(snap.Files))
	for _, f := range snap.Files {
		fileMap[f.Path] = f
	}
	if _, ok := fileMap["DCIM/photo.jpg"]; !ok {
		t.Fatalf("missing Phase A file DCIM/photo.jpg in atomic snapshot: %+v", snap.Files)
	}
	if _, ok := fileMap["Android/data/com.game/files/save.json"]; !ok {
		t.Fatalf("missing Phase B file Android/data/com.game/files/save.json in atomic snapshot: %+v", snap.Files)
	}
	for _, kind := range []string{"contacts", "device_info", "installed_apps"} {
		if _, ok := snap.Structured[kind]; !ok {
			t.Fatalf("missing structured dataset %q in atomic snapshot: %+v", kind, snap.Structured)
		}
	}
	// Verify Phase A chunks are counted as NewChunks / UploadedBytes even on a brand-new empty vault (StartChunkSeq == 0).
	if snap.Stats.NewChunks == 0 || snap.Stats.UploadedBytes < int64(len(photoBytes)) {
		t.Fatalf("expected Phase A chunks accounted as new on empty vault, got stats=%+v", snap.Stats)
	}

	// Ensure wireless_sync SSE state remained idle (isolated from hybrid sessions).
	srv.wirelessMu.Lock()
	wsState := srv.wirelessState.State
	srv.wirelessMu.Unlock()
	if wsState != "" && wsState != "idle" {
		t.Fatalf("expected wireless_sync state to stay isolated/idle during hybrid sync, got %q", wsState)
	}
}

func TestHybridUSBWiredBypassInvariant(t *testing.T) {
	r := openTestRepo(t)
	mgr, err := tlsauth.NewManager(filepath.Join(t.TempDir(), "tls"))
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	_ = issueMTLSClient(t, mgr, "HWUSB1", "USB Phone")

	runner := &hybridFakeRunner{
		serial:           "HWUSB1", // Physical USB serial (no host:port / _adb-tls-connect)
		hwSerial:         "HWUSB1",
		model:            "PGEM10",
		companionPresent: true,
		fullSDCardFiles: map[string][]byte{
			"DCIM/wired.jpg": []byte("usb-wired-bytes"),
		},
	}

	srv := NewServerWithOptions(r, "", WithTLSAuth(mgr, 8766), WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()
	httpTS := httptest.NewServer(srv.Handler())
	defer httpTS.Close()

	resp, err := http.Post(httpTS.URL+"/api/v1/adb/backup", "application/json", strings.NewReader(`{"serial":"HWUSB1"}`))
	if err != nil {
		t.Fatalf("POST backup: %v", err)
	}
	_ = resp.Body.Close()

	st := waitBackupDone(t, httpTS.URL)
	if st.State != "succeeded" || st.TransportMode != "usb" {
		t.Fatalf("expected succeeded usb backup, got %+v", st)
	}
	runner.mu.Lock()
	hybridCount := len(runner.triggeredHybrid)
	ranFull := runner.ranFullScan
	runner.mu.Unlock()
	if hybridCount != 0 || !ranFull {
		t.Fatalf("USB backup must stay 100%% wired (hybridCount=%d ranFull=%v)", hybridCount, ranFull)
	}
}

func TestHybridFastDeclineAndTimeoutFallback(t *testing.T) {
	cases := []struct {
		name           string
		declineReason  string
		expectReason   string
		hybridMode     string
		expectMode     string
	}{
		{
			name:          "fast_decline_missing_permission",
			declineReason: "missing_storage_permission",
			expectReason:  "missing_storage_permission",
			hybridMode:    "auto",
			expectMode:    "wifi_adb_fallback",
		},
		{
			name:         "handshake_timeout_legacy_apk",
			expectReason: "handshake_timeout",
			hybridMode:   "auto",
			expectMode:   "wifi_adb_fallback",
		},
		{
			name:         "explicit_adb_only",
			expectReason: "",
			hybridMode:   "adb_only",
			expectMode:   "wifi_adb",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := openTestRepo(t)
			mgr, err := tlsauth.NewManager(filepath.Join(t.TempDir(), "tls"))
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			mtlsClient := issueMTLSClient(t, mgr, "HWFALLBACK", "Phone")

			runner := &hybridFakeRunner{
				serial:           "192.168.1.60:40222",
				hwSerial:         "HWFALLBACK",
				model:            "PGEM10",
				companionPresent: true,
				fullSDCardFiles: map[string][]byte{
					"DCIM/fallback.jpg": []byte("fallback-wifi-adb-data"),
				},
			}

			srv := NewServerWithOptions(r, "", WithTLSAuth(mgr, 8766), WithADBClient(adb.NewClientWithRunner(runner)))
			srv.hybridHandshakeTimeout = 80 * time.Millisecond
			defer srv.Close()

			httpTS := httptest.NewServer(srv.Handler())
			defer httpTS.Close()
			tlsTS := httptest.NewUnstartedServer(srv.Handler())
			tlsTS.TLS = mgr.TLSConfig()
			tlsTS.StartTLS()
			defer tlsTS.Close()

			if tc.declineReason != "" {
				runner.onHybridTrigger = func(sid string) {
					body, _ := json.Marshal(map[string]string{"reason": tc.declineReason})
					resp, err := mtlsClient.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/hybrid/decline", "application/json", bytes.NewReader(body))
					if err == nil {
						_ = resp.Body.Close()
					}
				}
			}

			reqBody, _ := json.Marshal(map[string]any{
				"serial":      "192.168.1.60:40222",
				"hybrid_mode": tc.hybridMode,
			})
			resp, err := http.Post(httpTS.URL+"/api/v1/adb/backup", "application/json", bytes.NewReader(reqBody))
			if err != nil {
				t.Fatalf("POST backup: %v", err)
			}
			_ = resp.Body.Close()

			st := waitBackupDone(t, httpTS.URL)
			if st.State != "succeeded" {
				t.Fatalf("expected fallback backup succeeded, got %+v", st)
			}
			if st.TransportMode != tc.expectMode || st.FallbackReason != tc.expectReason {
				t.Fatalf("expected mode=%q reason=%q, got mode=%q reason=%q", tc.expectMode, tc.expectReason, st.TransportMode, st.FallbackReason)
			}
			runner.mu.Lock()
			ranFull := runner.ranFullScan
			runner.mu.Unlock()
			if !ranFull {
				t.Fatalf("expected full Wi-Fi ADB scan on fallback")
			}
		})
	}
}

func TestHybridCancelNeverFallsBackAndSavesIncompleteAfterUpload(t *testing.T) {
	r := openTestRepo(t)
	mgr, err := tlsauth.NewManager(filepath.Join(t.TempDir(), "tls"))
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	mtlsClient := issueMTLSClient(t, mgr, "HWCANCEL", "Phone")

	uploadedCh := make(chan string, 1)
	cancelObsCh := make(chan int, 1)

	fileBytes := []byte("uploaded-before-cancel")
	hashArr := blake3.Sum256(fileBytes)
	hashHex := hex.EncodeToString(hashArr[:])

	runner := &hybridFakeRunner{
		serial:           "192.168.1.70:40222",
		hwSerial:         "HWCANCEL",
		model:            "PGEM10",
		companionPresent: true,
	}

	srv := NewServerWithOptions(r, "", WithTLSAuth(mgr, 8766), WithADBClient(adb.NewClientWithRunner(runner)))
	srv.hybridHandshakeTimeout = 2 * time.Second
	srv.hybridInactivityTimeout = 5 * time.Second
	defer srv.Close()

	httpTS := httptest.NewServer(srv.Handler())
	defer httpTS.Close()
	tlsTS := httptest.NewUnstartedServer(srv.Handler())
	tlsTS.TLS = mgr.TLSConfig()
	tlsTS.StartTLS()
	defer tlsTS.Close()

	runner.onHybridTrigger = func(sid string) {
		ackBody, _ := json.Marshal(map[string]string{"device_id": "HWCANCEL"})
		resp, _ := mtlsClient.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/hybrid/ack", "application/json", bytes.NewReader(ackBody))
		if resp != nil {
			_ = resp.Body.Close()
		}
		putReq, _ := http.NewRequest(http.MethodPut, tlsTS.URL+"/api/v1/chunks/"+hashHex, bytes.NewReader(fileBytes))
		putResp, _ := mtlsClient.Do(putReq)
		if putResp != nil {
			_ = putResp.Body.Close()
		}
		filesBody, _ := json.Marshal(map[string]any{
			"files": []repo.FileEntry{{
				Path:    "DCIM/keep_me.jpg",
				Size:    int64(len(fileBytes)),
				MtimeNs: 1700000100000000000,
				Mode:    "0644",
				Chunks:  []string{hashHex},
			}},
		})
		fResp, _ := mtlsClient.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/files", "application/json", bytes.NewReader(filesBody))
		if fResp != nil {
			_ = fResp.Body.Close()
		}
		uploadedCh <- sid

		// Poll until PC cancels and verifies we receive 409 session_canceled (or 404 after cleanup).
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			cResp, err := mtlsClient.Post(tlsTS.URL+"/api/v1/sessions/"+sid+"/files", "application/json", bytes.NewReader(filesBody))
			if err == nil {
				code := cResp.StatusCode
				_ = cResp.Body.Close()
				if code == http.StatusConflict || code == http.StatusNotFound {
					cancelObsCh <- code
					return
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		cancelObsCh <- 0
	}

	resp, err := http.Post(httpTS.URL+"/api/v1/adb/backup", "application/json", strings.NewReader(`{"serial":"192.168.1.70:40222"}`))
	if err != nil {
		t.Fatalf("POST backup: %v", err)
	}
	_ = resp.Body.Close()

	select {
	case <-uploadedCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for Phase A file upload")
	}

	cResp, err := http.Post(httpTS.URL+"/api/v1/adb/backup/cancel", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("POST cancel: %v", err)
	}
	_ = cResp.Body.Close()

	st := waitBackupDone(t, httpTS.URL)
	if st.State != "failed" || st.Error != "backup canceled" {
		t.Fatalf("expected failed/canceled without fallback, got %+v", st)
	}
	runner.mu.Lock()
	ranFull := runner.ranFullScan
	runner.mu.Unlock()
	if ranFull {
		t.Fatalf("canceled hybrid backup must NEVER fall back to full Wi-Fi ADB")
	}

	// Verify incomplete:true snapshot persisted DCIM/keep_me.jpg for next baseline reuse.
	if st.Snapshot == nil || !st.Snapshot.Incomplete {
		t.Fatalf("expected incomplete:true partial snapshot after Phase A upload cancel, got %+v", st.Snapshot)
	}
	fullSnap, err := r.GetSnapshot(st.Snapshot.ID)
	if err != nil || len(fullSnap.Files) != 1 || fullSnap.Files[0].Path != "DCIM/keep_me.jpg" {
		t.Fatalf("expected partial snapshot to preserve DCIM/keep_me.jpg, got %+v err=%v", fullSnap, err)
	}

	obsCode := <-cancelObsCh
	if obsCode != http.StatusConflict && obsCode != http.StatusNotFound {
		t.Fatalf("expected Companion to observe 409/404 after cancel, got %d", obsCode)
	}
}

func TestHybridInvalidModeRejected(t *testing.T) {
	r := openTestRepo(t)
	srv := NewServerWithOptions(r, "", WithADBClient(adb.NewClientWithRunner(&hybridFakeRunner{})))
	defer srv.Close()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/adb/backup", strings.NewReader(`{"hybrid_mode":"invalid_val"}`))
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid hybrid_mode, got %d (%s)", rec.Code, rec.Body.String())
	}
}

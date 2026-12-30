package api

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/chunker"
	"droidshadow/server/internal/crypto"
	"droidshadow/server/internal/repo"

	"lukechampine.com/blake3"
)

func openTestRepo(t *testing.T) *repo.Repo {
	t.Helper()
	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("api-test-salt-16"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	r, err := repo.Init(t.TempDir(), "test-pw", &repo.InitOptions{
		Chunker:     chunker.Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768},
		MaxPackSize: 1024 * 1024,
		KDFParams:   &kdf,
	})
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func TestProtocolEndToEndAndAuth(t *testing.T) {
	r := openTestRepo(t)
	srv := NewServer(r, "super-secret-token")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := ts.Client()

	// 1. Health endpoint works without bearer token; protected endpoints require token.
	resp, err := client.Get(ts.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET health failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on health, got %d", resp.StatusCode)
	}

	resp, err = client.Get(ts.URL + "/api/v1/snapshots")
	if err != nil {
		t.Fatalf("GET snapshots unauth failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	const token = "super-secret-token"

	// 2. Full session #1: start -> manifest -> chunks/exists -> PUT chunk (and bad hash check) -> files -> structured -> commit.
	var start1 startSessionResp
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/start", token, map[string]any{
		"device_id":       "oppo-find-x6-pro",
		"device_model":    "PGEM10",
		"android_version": "15",
	}, http.StatusOK, &start1)

	chk, err := chunker.New(start1.Chunker)
	if err != nil {
		t.Fatalf("chunker.New failed: %v", err)
	}

	fileA := makeDeterministicPayload(64*1024, 11)
	fileB := []byte("Find X6 Pro notes v1")

	var man1 manifestResp
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+start1.SessionID+"/manifest", token, map[string]any{
		"files": []map[string]any{
			{"path": "DCIM/photo_a.bin", "size": len(fileA), "mtime_ns": 1000, "mode": "0644"},
			{"path": "Documents/note.txt", "size": len(fileB), "mtime_ns": 2000, "mode": "0644"},
		},
	}, http.StatusOK, &man1)
	if len(man1.NeedUpload) != 2 || len(man1.Unchanged) != 0 {
		t.Fatalf("unexpected manifest #1: %+v", man1)
	}

	// Verify bad hash returns 400 on PUT /chunks/{hash}.
	badHash := "0000000000000000000000000000000000000000000000000000000000000000"
	doRawReq(t, client, http.MethodPut, ts.URL+"/api/v1/chunks/"+badHash, token, "application/octet-stream", []byte("corrupt"), http.StatusBadRequest)

	entryA := uploadFileChunks(t, client, ts.URL, token, chk, "DCIM/photo_a.bin", 1000, fileA)
	entryB := uploadFileChunks(t, client, ts.URL, token, chk, "Documents/note.txt", 2000, fileB)

	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+start1.SessionID+"/files", token, map[string]any{
		"files": []repo.FileEntry{entryA, entryB},
	}, http.StatusOK, nil)

	installedAppsJSON := []byte(`[{"package_name":"com.tencent.mm","app_name":"WeChat","version_name":"8.0.50"}]`)
	contactsJSON := []byte(`[{"name":"Alice","phone":"13800138000"}]`)
	doRawReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+start1.SessionID+"/structured/installed_apps", token, "application/json", installedAppsJSON, http.StatusOK)
	doRawReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+start1.SessionID+"/structured/contacts", token, "application/json", contactsJSON, http.StatusOK)

	var snap1 repo.Snapshot
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+start1.SessionID+"/commit", token, map[string]any{
		"tags": []string{"usb-initial"},
	}, http.StatusOK, &snap1)
	if snap1.Stats.TotalFiles != 2 || snap1.Stats.ChangedFiles != 2 || snap1.Stats.NewChunks == 0 {
		t.Fatalf("unexpected snap1 stats: %+v", snap1.Stats)
	}

	// 3. Incremental session #2 with last_snapshot_id:
	//    fileB is unchanged; fileA has 100 bytes modified near the front.
	fileAMod := make([]byte, len(fileA))
	copy(fileAMod, fileA)
	for i := 0; i < 100; i++ {
		fileAMod[500+i] ^= 0xAA
	}

	var start2 startSessionResp
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/start", token, map[string]any{
		"device_id":        "oppo-find-x6-pro",
		"last_snapshot_id": snap1.ID,
	}, http.StatusOK, &start2)

	var man2 manifestResp
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+start2.SessionID+"/manifest", token, map[string]any{
		"files": []map[string]any{
			{"path": "DCIM/photo_a.bin", "size": len(fileAMod), "mtime_ns": 3000, "mode": "0644"},
			{"path": "Documents/note.txt", "size": len(fileB), "mtime_ns": 2000, "mode": "0644"},
		},
	}, http.StatusOK, &man2)
	if len(man2.Unchanged) != 1 || man2.Unchanged[0] != "Documents/note.txt" {
		t.Fatalf("expected Documents/note.txt unchanged, got: %+v", man2)
	}
	if len(man2.NeedUpload) != 1 || man2.NeedUpload[0] != "DCIM/photo_a.bin" {
		t.Fatalf("expected DCIM/photo_a.bin in need_upload, got: %+v", man2)
	}

	entryAMod := uploadFileChunks(t, client, ts.URL, token, chk, "DCIM/photo_a.bin", 3000, fileAMod)
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+start2.SessionID+"/files", token, map[string]any{
		"files": []repo.FileEntry{entryAMod},
	}, http.StatusOK, nil)

	var snap2 repo.Snapshot
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+start2.SessionID+"/commit", token, nil, http.StatusOK, &snap2)
	if snap2.Stats.UnchangedFiles != 1 || snap2.Stats.ChangedFiles != 1 {
		t.Fatalf("unexpected snap2 file counts: %+v", snap2.Stats)
	}
	if snap2.Stats.ReusedChunks == 0 || snap2.Stats.DedupSavedBytes <= 0 {
		t.Fatalf("expected reused chunks and dedup savings in snap2: %+v", snap2.Stats)
	}

	// 4. Verify snapshot list, single snapshot, file download, and structured dataset download.
	var listResp struct {
		Snapshots []*repo.Snapshot `json:"snapshots"`
	}
	doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/snapshots", token, nil, http.StatusOK, &listResp)
	if len(listResp.Snapshots) != 2 {
		t.Fatalf("expected 2 snapshots, got %d", len(listResp.Snapshots))
	}
	if len(snap1.Files) != 0 || len(listResp.Snapshots[0].Files) != 0 {
		t.Fatalf("expected commit and snapshot list summaries to omit Files, got commit=%d list=%d", len(snap1.Files), len(listResp.Snapshots[0].Files))
	}

	var fetchedSnap1 repo.Snapshot
	doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/snapshots/"+snap1.ID, token, nil, http.StatusOK, &fetchedSnap1)
	if fetchedSnap1.ID != snap1.ID || len(fetchedSnap1.Files) != 2 {
		t.Fatalf("expected full snapshot detail with 2 files for %s, got id=%s files=%d", snap1.ID, fetchedSnap1.ID, len(fetchedSnap1.Files))
	}

	gotFileA := doGetRaw(t, client, ts.URL+"/api/v1/snapshots/"+snap1.ID+"/file?path=DCIM/photo_a.bin", token, http.StatusOK)
	if !bytes.Equal(gotFileA, fileA) {
		t.Fatalf("downloaded snap1 fileA mismatch")
	}

	gotFileAMod := doGetRaw(t, client, ts.URL+"/api/v1/snapshots/latest/file?path=DCIM/photo_a.bin", token, http.StatusOK)
	if !bytes.Equal(gotFileAMod, fileAMod) {
		t.Fatalf("downloaded latest fileA mismatch")
	}

	gotApps := doGetRaw(t, client, ts.URL+"/api/v1/snapshots/"+snap1.ID+"/structured/installed_apps", token, http.StatusOK)
	if !bytes.Equal(gotApps, installedAppsJSON) {
		t.Fatalf("downloaded installed_apps mismatch: %q", string(gotApps))
	}
}

func uploadFileChunks(t *testing.T, client *http.Client, baseURL, token string, chk *chunker.Chunker, path string, mtimeNs int64, data []byte) repo.FileEntry {
	t.Helper()

	type chunkPart struct {
		hash string
		data []byte
	}
	var parts []chunkPart
	var hashes []string

	sumAll := blake3.Sum256(data)
	if err := chk.Split(bytes.NewReader(data), func(chunk []byte) error {
		cp := make([]byte, len(chunk))
		copy(cp, chunk)
		s := blake3.Sum256(cp)
		h := hex.EncodeToString(s[:])
		parts = append(parts, chunkPart{hash: h, data: cp})
		hashes = append(hashes, h)
		return nil
	}); err != nil {
		t.Fatalf("Split failed: %v", err)
	}

	var existsResp struct {
		Missing []string `json:"missing"`
	}
	doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/chunks/exists", token, map[string]any{
		"hashes": hashes,
	}, http.StatusOK, &existsResp)

	missingSet := make(map[string]bool, len(existsResp.Missing))
	for _, m := range existsResp.Missing {
		missingSet[m] = true
	}

	for _, p := range parts {
		if !missingSet[p.hash] {
			continue
		}
		doRawReq(t, client, http.MethodPut, baseURL+"/api/v1/chunks/"+p.hash, token, "application/octet-stream", p.data, http.StatusOK)
		delete(missingSet, p.hash)
	}

	return repo.FileEntry{
		Path:        path,
		Size:        int64(len(data)),
		MtimeNs:     mtimeNs,
		Mode:        "0644",
		Chunks:      hashes,
		ContentHash: hex.EncodeToString(sumAll[:]),
	}
}

func doJSONReq(t *testing.T, client *http.Client, method, url, token string, reqBody any, wantStatus int, out any) {
	t.Helper()
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d != %d, body=%s", method, url, resp.StatusCode, wantStatus, string(respBytes))
	}
	if out != nil {
		if err := json.Unmarshal(respBytes, out); err != nil {
			t.Fatalf("%s %s: decode response %s: %v", method, url, string(respBytes), err)
		}
	}
}

func doRawReq(t *testing.T, client *http.Client, method, url, token, contentType string, payload []byte, wantStatus int) []byte {
	t.Helper()
	req, err := http.NewRequest(method, url, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", contentType)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d != %d, body=%s", method, url, resp.StatusCode, wantStatus, string(respBytes))
	}
	return respBytes
}

func doGetRaw(t *testing.T, client *http.Client, url, token string, wantStatus int) []byte {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s failed: %v", url, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("GET %s: status %d != %d, body=%s", url, resp.StatusCode, wantStatus, string(respBytes))
	}
	return respBytes
}

func makeDeterministicPayload(size int, seed int64) []byte {
	rng := rand.New(rand.NewSource(seed))
	b := make([]byte, size)
	_, _ = rng.Read(b)
	return b
}

type mockADBRunner struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (m *mockADBRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(args) >= 2 && args[0] == "devices" {
		return []byte("List of devices attached\nX6TEST\tdevice product:PGEM10 model:PGEM10 device:OP5929L1\n"), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		cmdStr := strings.Join(args[3:], " ")
		switch {
		case strings.Contains(cmdStr, "getprop "):
			return []byte("OPPO\n__DS_SEP__\nPGEM10\n__DS_SEP__\nFind X6 Pro\n__DS_SEP__\nOPPO Find X6 Pro\n__DS_SEP__\n15\n__DS_SEP__\n35\n__DS_SEP__\nfp\n"), nil, nil
		case strings.Contains(cmdStr, "pm list packages"):
			return []byte("package:com.tencent.mm installer=com.heytap.market versionCode:2740\n"), nil, nil
		case strings.HasPrefix(cmdStr, "find "):
			var out strings.Builder
			for p, data := range m.files {
				statPath := strings.Replace(p, "/sdcard/", "/sdcard/./", 1)
				fmt.Fprintf(&out, "%d 1700001000 644 %s\n", len(data), statPath)
			}
			out.WriteString("__DS_SCAN_EOF__:0\n")
			return []byte(out.String()), nil, nil
		}
	}
	return nil, nil, fmt.Errorf("unexpected mock adb Run: %v", args)
}

func (m *mockADBRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(args) >= 4 && args[0] == "-s" && args[2] == "exec-out" {
		cmdStr := args[3]
		if idx := strings.LastIndex(cmdStr, "' _ '"); idx >= 0 && strings.HasSuffix(cmdStr, "'") {
			quotedPath := cmdStr[idx+len("' _ '") : len(cmdStr)-1]
			p := strings.ReplaceAll(quotedPath, `'\''`, "'")
			if data, ok := m.files[p]; ok {
				framed := make([]byte, 0, len("__DS_OK__\n")+len(data))
				framed = append(framed, "__DS_OK__\n"...)
				framed = append(framed, data...)
				return io.NopCloser(bytes.NewReader(framed)), func() ([]byte, error) { return nil, nil }, nil
			}
		}
	}
	return nil, nil, fmt.Errorf("unexpected mock adb Stream: %v", args)
}

func TestInlinePreviewAndADBEndpoints(t *testing.T) {
	r := openTestRepo(t)
	mockADB := adb.NewClientWithRunner(&mockADBRunner{
		files: map[string][]byte{
			"/sdcard/DCIM/sample.png":    {0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A},
			"/sdcard/Documents/note.txt": []byte("hello inline preview"),
		},
	})

	srv := NewServerWithOptions(r, "", WithADBClient(mockADB))
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// 1. Query attached ADB devices.
	var devResp struct {
		Available bool            `json:"available"`
		Devices   []ADBDeviceView `json:"devices"`
	}
	doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/adb/devices", "", nil, http.StatusOK, &devResp)
	if !devResp.Available || len(devResp.Devices) != 1 || devResp.Devices[0].MarketName != "OPPO Find X6 Pro" {
		t.Fatalf("unexpected adb devices response: %+v", devResp)
	}

	// 2. Trigger async USB ADB backup and poll status until succeeded.
	var job ADBBackupState
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/adb/backup", "", map[string]any{}, http.StatusAccepted, &job)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/adb/backup/status", "", nil, http.StatusOK, &job)
		if job.State == "succeeded" || job.State == "failed" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if job.State != "succeeded" || job.Snapshot == nil {
		t.Fatalf("expected ADB backup to succeed, got state=%q err=%q", job.State, job.Error)
	}

	// 3. Verify ?inline=1 MIME headers & ?download=1 Content-Disposition on snapshot files.
	pngResp, err := client.Get(ts.URL + "/api/v1/snapshots/" + job.Snapshot.ID + "/file?path=DCIM/sample.png&inline=1")
	if err != nil {
		t.Fatalf("GET inline png failed: %v", err)
	}
	pngBody, _ := io.ReadAll(pngResp.Body)
	_ = pngResp.Body.Close()
	if pngResp.StatusCode != http.StatusOK || pngResp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("unexpected inline png headers/status: status=%d ct=%q", pngResp.StatusCode, pngResp.Header.Get("Content-Type"))
	}
	if pngResp.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(pngResp.Header.Get("Content-Disposition"), "inline") {
		t.Fatalf("missing inline safety headers: %v", pngResp.Header)
	}
	if !bytes.Equal(pngBody, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		t.Fatalf("inline png body mismatch")
	}

	txtResp, err := client.Get(ts.URL + "/api/v1/snapshots/" + job.Snapshot.ID + "/file?path=Documents/note.txt&download=1")
	if err != nil {
		t.Fatalf("GET download txt failed: %v", err)
	}
	_ = txtResp.Body.Close()
	if !strings.Contains(txtResp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("expected attachment disposition, got %q", txtResp.Header.Get("Content-Disposition"))
	}
}

func TestStructuredOnlySessionMergesIntoLatestSnapshot(t *testing.T) {
	r := openTestRepo(t)
	srv := NewServer(r, "")
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// Create an existing ADB snapshot with 1 file.
	baseSnap := &repo.Snapshot{
		DeviceID:    "X6SERIAL",
		DeviceModel: "OPPO Find X6 Pro",
		Source:      "adb",
		Files: []repo.FileEntry{
			{Path: "DCIM/a.jpg", Size: 123, MtimeNs: 1000},
		},
		Structured: map[string]repo.BlobRef{
			"device_info": {Name: "device_info", Size: 10},
		},
		Stats: repo.SnapshotStats{TotalFiles: 1, TotalBytes: 133},
	}
	if err := r.WriteSnapshot(baseSnap); err != nil {
		t.Fatalf("WriteSnapshot failed: %v", err)
	}

	// Start a structured-only companion session (0 files).
	var startResp startSessionResp
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/start", "", map[string]any{
		"device_id":       "oppo-pgem10",
		"device_model":    "OPPO PGEM10",
		"android_version": "15",
	}, http.StatusOK, &startResp)

	contactsJSON := []byte(`[{"id":"1","display_name":"Alice","phones":["13800138000"]}]`)
	smsJSON := []byte(`[{"id":"1","thread_id":1,"address":"10086","body":"hi","date_ms":1700000000000,"type":"inbox","read":true}]`)
	doRawReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startResp.SessionID+"/structured/contacts", "", "application/json", contactsJSON, http.StatusOK)
	doRawReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startResp.SessionID+"/structured/sms", "", "application/json", smsJSON, http.StatusOK)

	var committed repo.Snapshot
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startResp.SessionID+"/commit", "", map[string]any{
		"tags": []string{"android-companion"},
	}, http.StatusOK, &committed)

	if committed.ID != baseSnap.ID {
		t.Fatalf("expected structured-only session to merge into %s, got new snapshot %s", baseSnap.ID, committed.ID)
	}

	var listResp struct {
		Snapshots []*repo.Snapshot `json:"snapshots"`
	}
	doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/snapshots", "", nil, http.StatusOK, &listResp)
	if len(listResp.Snapshots) != 1 {
		t.Fatalf("expected 1 merged snapshot in timeline, got %d", len(listResp.Snapshots))
	}

	gotContacts := doGetRaw(t, client, ts.URL+"/api/v1/snapshots/"+baseSnap.ID+"/structured/contacts", "", http.StatusOK)
	if !bytes.Equal(gotContacts, contactsJSON) {
		t.Fatalf("contacts mismatch: %q", string(gotContacts))
	}
	gotSms := doGetRaw(t, client, ts.URL+"/api/v1/snapshots/"+baseSnap.ID+"/structured/sms", "", http.StatusOK)
	if !bytes.Equal(gotSms, smsJSON) {
		t.Fatalf("sms mismatch: %q", string(gotSms))
	}
}

func TestSnapshotDeleteAndVaultGC(t *testing.T) {
	r := openTestRepo(t)
	srv := NewServer(r, "")
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	payload1 := bytes.Repeat([]byte("snap1-only-"), 600)
	res1, err := r.PutStream(bytes.NewReader(payload1))
	if err != nil {
		t.Fatalf("PutStream 1 failed: %v", err)
	}
	snap1 := &repo.Snapshot{
		ID:       "20261121T090000Z-1111aaaa",
		DeviceID: "dev1",
		Source:   "adb",
		Files:    []repo.FileEntry{{Path: "a.bin", Size: res1.TotalBytes, Chunks: res1.Chunks, ContentHash: res1.ContentHash}},
	}
	if err := r.WriteSnapshot(snap1); err != nil {
		t.Fatalf("WriteSnapshot 1 failed: %v", err)
	}

	// DELETE /api/v1/snapshots/{id}
	var delResp map[string]any
	doJSONReq(t, client, http.MethodDelete, ts.URL+"/api/v1/snapshots/"+snap1.ID, "", nil, http.StatusOK, &delResp)
	if ok, _ := delResp["ok"].(bool); !ok {
		t.Fatalf("expected ok=true on delete, got %+v", delResp)
	}

	// POST /api/v1/vault/gc
	var gcRep repo.GCReport
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/vault/gc", "", map[string]any{
		"keep_last": 0,
	}, http.StatusOK, &gcRep)
	if gcRep.RemovedChunks == 0 || gcRep.RemovedPacks == 0 {
		t.Fatalf("expected unreferenced chunks and packs removed, got %+v", gcRep)
	}
}

func TestSessionInheritsInstalledAppsAndHomescreenPages(t *testing.T) {
	r := openTestRepo(t)
	srv := NewServer(r, "")
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()
	chk := r.Chunker()

	// Seed an earlier ADB snapshot for device HW1 with installed_apps, homescreen_pages, and device_info.
	appsJSON := []byte(`[{"package_name":"com.example.app","app_name":"Example","version_name":"1.0"}]`)
	appsPut, err := r.PutStream(bytes.NewReader(appsJSON))
	if err != nil {
		t.Fatalf("PutStream apps failed: %v", err)
	}
	hsPNG := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x01, 0x02}
	hsPut, err := r.PutStream(bytes.NewReader(hsPNG))
	if err != nil {
		t.Fatalf("PutStream homescreen failed: %v", err)
	}
	devInfoPut, err := r.PutStream(strings.NewReader(`{"serial":"HW1"}`))
	if err != nil {
		t.Fatalf("PutStream device_info failed: %v", err)
	}

	adbSnap := &repo.Snapshot{
		ID:          "20261128T010000Z-adb00001",
		DeviceID:    "HW1",
		DeviceModel: "Find X6 Pro",
		Source:      "adb",
		CreatedAt:   time.Now().UTC().Add(-2 * time.Hour),
		Structured: map[string]repo.BlobRef{
			"installed_apps": {
				Name:        "installed_apps",
				Size:        appsPut.TotalBytes,
				Chunks:      appsPut.Chunks,
				ContentHash: appsPut.ContentHash,
			},
			"device_info": {
				Name:        "device_info",
				Size:        devInfoPut.TotalBytes,
				Chunks:      devInfoPut.Chunks,
				ContentHash: devInfoPut.ContentHash,
			},
		},
		HomescreenPages: []repo.HomescreenPage{
			{
				Index:       0,
				Label:       "home",
				Width:       1080,
				Height:      2400,
				Size:        hsPut.TotalBytes,
				Chunks:      hsPut.Chunks,
				ContentHash: hsPut.ContentHash,
			},
		},
	}
	if err := r.WriteSnapshot(adbSnap); err != nil {
		t.Fatalf("WriteSnapshot adbSnap failed: %v", err)
	}

	// Seed a newer snapshot for a different device (HW2) with its own apps/homescreen to ensure no cross-device leakage.
	otherAppsPut, err := r.PutStream(strings.NewReader(`[{"package_name":"com.other.app"}]`))
	if err != nil {
		t.Fatalf("PutStream otherApps failed: %v", err)
	}
	otherSnap := &repo.Snapshot{
		ID:          "20261128T013000Z-adb00002",
		DeviceID:    "HW2",
		DeviceModel: "Find X6 Pro",
		Source:      "adb",
		CreatedAt:   time.Now().UTC().Add(-90 * time.Minute),
		Structured: map[string]repo.BlobRef{
			"installed_apps": {
				Name:        "installed_apps",
				Size:        otherAppsPut.TotalBytes,
				Chunks:      otherAppsPut.Chunks,
				ContentHash: otherAppsPut.ContentHash,
			},
		},
	}
	if err := r.WriteSnapshot(otherSnap); err != nil {
		t.Fatalf("WriteSnapshot otherSnap failed: %v", err)
	}

	// Seed a newer protocol-v1 snapshot for HW1 that lacks installed_apps and homescreen_pages
	// (simulating a prior wireless backup created before inheritance was fixed).
	staleV1Snap := &repo.Snapshot{
		ID:          "20261128T020000Z-v1000001",
		DeviceID:    "HW1",
		DeviceModel: "Find X6 Pro",
		Source:      "protocol-v1",
		CreatedAt:   time.Now().UTC().Add(-1 * time.Hour),
	}
	if err := r.WriteSnapshot(staleV1Snap); err != nil {
		t.Fatalf("WriteSnapshot staleV1Snap failed: %v", err)
	}

	// 1. Start wireless session with last_snapshot_id="latest" (resolves to staleV1Snap for HW1).
	var startResp startSessionResp
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/start", "", map[string]any{
		"device_id":        "HW1",
		"device_model":     "Find X6 Pro",
		"android_version":  "15",
		"last_snapshot_id": "latest",
	}, http.StatusOK, &startResp)

	entry := uploadFileChunks(t, client, ts.URL, "", chk, "DCIM/test.jpg", 1000, []byte("wireless-photo-bytes"))
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startResp.SessionID+"/files", "", map[string]any{
		"files": []repo.FileEntry{entry},
	}, http.StatusOK, nil)

	var committed repo.Snapshot
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startResp.SessionID+"/commit", "", map[string]any{
		"tags": []string{"android-companion"},
	}, http.StatusOK, &committed)

	if _, ok := committed.Structured["installed_apps"]; !ok {
		t.Fatalf("expected committed wireless snapshot to inherit installed_apps, got %+v", committed.Structured)
	}
	if _, ok := committed.Structured["device_info"]; ok {
		t.Fatalf("expected device_info NOT to be inherited from baseline")
	}
	if len(committed.HomescreenPages) != 1 || committed.HomescreenPages[0].Label != "home" {
		t.Fatalf("expected committed wireless snapshot to inherit homescreen_pages, got %+v", committed.HomescreenPages)
	}

	gotApps := doGetRaw(t, client, ts.URL+"/api/v1/snapshots/"+committed.ID+"/structured/installed_apps", "", http.StatusOK)
	if !bytes.Equal(gotApps, appsJSON) {
		t.Fatalf("inherited installed_apps mismatch: got %q, want %q", string(gotApps), string(appsJSON))
	}
	gotHS := doGetRaw(t, client, ts.URL+"/api/v1/snapshots/"+committed.ID+"/homescreen/0", "", http.StatusOK)
	if !bytes.Equal(gotHS, hsPNG) {
		t.Fatalf("inherited homescreen page 0 mismatch")
	}

	// 2. Verify a different device (HW3) does NOT inherit HW1's assets even when last_snapshot_id is empty.
	var startHW3 startSessionResp
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/start", "", map[string]any{
		"device_id":       "HW3",
		"device_model":    "Find X6 Pro",
		"android_version": "15",
	}, http.StatusOK, &startHW3)
	entry3 := uploadFileChunks(t, client, ts.URL, "", chk, "DCIM/hw3.jpg", 1000, []byte("hw3-photo"))
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startHW3.SessionID+"/files", "", map[string]any{
		"files": []repo.FileEntry{entry3},
	}, http.StatusOK, nil)
	var committedHW3 repo.Snapshot
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startHW3.SessionID+"/commit", "", nil, http.StatusOK, &committedHW3)
	if _, ok := committedHW3.Structured["installed_apps"]; ok {
		t.Fatalf("expected HW3 NOT to inherit HW1 installed_apps")
	}
	if len(committedHW3.HomescreenPages) != 0 {
		t.Fatalf("expected HW3 NOT to inherit HW1 homescreen_pages, got %+v", committedHW3.HomescreenPages)
	}

	// 3. Verify CommitIncomplete does NOT inherit installed_apps or homescreen_pages.
	var startInc startSessionResp
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/start", "", map[string]any{
		"device_id":        "HW1",
		"device_model":     "Find X6 Pro",
		"android_version":  "15",
		"last_snapshot_id": committed.ID,
	}, http.StatusOK, &startInc)
	sessInc, err := srv.sessions.Get(startInc.SessionID)
	if err != nil {
		t.Fatalf("sessions.Get failed: %v", err)
	}
	entryInc := uploadFileChunks(t, client, ts.URL, "", chk, "DCIM/inc.jpg", 1000, []byte("inc-photo"))
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+startInc.SessionID+"/files", "", map[string]any{
		"files": []repo.FileEntry{entryInc},
	}, http.StatusOK, nil)
	incSnap, err := sessInc.CommitIncomplete(r, "disconnect")
	if err != nil {
		t.Fatalf("CommitIncomplete failed: %v", err)
	}
	if _, ok := incSnap.Structured["installed_apps"]; ok {
		t.Fatalf("expected incomplete snapshot NOT to inherit installed_apps")
	}
	if len(incSnap.HomescreenPages) != 0 {
		t.Fatalf("expected incomplete snapshot NOT to inherit homescreen_pages")
	}
}

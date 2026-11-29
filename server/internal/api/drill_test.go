package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/repo"
)

func waitDrillDone(t *testing.T, client *http.Client, baseURL string) DrillJobState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(baseURL + "/api/v1/drill/status")
		if err != nil {
			t.Fatalf("get drill status: %v", err)
		}
		var st DrillJobState
		err = json.NewDecoder(resp.Body).Decode(&st)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("decode drill status: %v", err)
		}
		if st.State != "running" && st.State != "idle" {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for drill job completion")
	return DrillJobState{}
}

func TestVaultVerifyDryRunPreviewAndLockLifecycle(t *testing.T) {
	vm, err := NewVaultManager("")
	if err != nil {
		t.Fatal(err)
	}
	repoDir := filepath.Join(t.TempDir(), "vault")
	if _, err := vm.InitVault(repoDir, "pw-123", nil); err != nil {
		t.Fatal(err)
	}
	r := vm.ActiveRepo()
	if r == nil {
		t.Fatal("expected unlocked active repo")
	}

	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "doc.txt"), []byte("important text"), 0o644); err != nil {
		t.Fatal(err)
	}
	baseSnap, err := repo.BackupDir(r, src, "DEV1", "")
	if err != nil {
		t.Fatal(err)
	}

	contactsPayload := []byte(`[{"id":"1","display_name":"Bob Tester","phones":["+15550101"]}]`)
	smsPayload := []byte(`[{"id":"1","thread_id":1,"address":"+15550101","body":"Hidden SMS Body","date_ms":1730000000000,"type":"inbox","read":true}]`)
	cRes, err := r.PutStream(bytes.NewReader(contactsPayload))
	if err != nil {
		t.Fatal(err)
	}
	sRes, err := r.PutStream(bytes.NewReader(smsPayload))
	if err != nil {
		t.Fatal(err)
	}
	snap := &repo.Snapshot{
		ParentID:    baseSnap.ID,
		DeviceID:    "DEV1",
		DeviceModel: "TestPhone",
		Source:      "protocol-v1",
		CreatedAt:   time.Now().UTC(),
		Files:       baseSnap.Files,
		Structured: map[string]repo.BlobRef{
			"contacts": {Name: "contacts.json", Size: cRes.TotalBytes, Chunks: cRes.Chunks, ContentHash: cRes.ContentHash},
			"sms":      {Name: "sms.json", Size: sRes.TotalBytes, Chunks: sRes.Chunks, ContentHash: sRes.ContentHash},
		},
		Stats: baseSnap.Stats,
	}
	if err := r.WriteSnapshot(snap); err != nil {
		t.Fatal(err)
	}

	srv := NewServerWithOptions(nil, "", WithVaultManager(vm))
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// 1. Vault-wide verify.
	vResp, err := client.Post(ts.URL+"/api/v1/vault/verify", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	vResp.Body.Close()
	if vResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 from vault verify, got %d", vResp.StatusCode)
	}
	vState := waitDrillDone(t, client, ts.URL)
	if vState.State != "succeeded" || vState.Verify == nil || vState.Verify.Status != "passed" {
		t.Fatalf("expected vault verify to pass, got %+v", vState)
	}
	if !vState.HasReport {
		t.Fatalf("expected sanitized report flag true")
	}

	// 2. Snapshot dry-run with local target (must NOT create dest_dir).
	ghostDest := filepath.Join(t.TempDir(), "must-not-exist")
	dryBody, _ := json.Marshal(map[string]any{
		"verify_chunks":     true,
		"verify_structured": true,
		"target":            "local",
		"dest_dir":          ghostDest,
		"conflict":          "skip",
	})
	dResp, err := client.Post(ts.URL+"/api/v1/snapshots/"+snap.ID+"/dry-run", "application/json", bytes.NewReader(dryBody))
	if err != nil {
		t.Fatal(err)
	}
	dResp.Body.Close()
	if dResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 from snapshot dry-run, got %d", dResp.StatusCode)
	}
	dState := waitDrillDone(t, client, ts.URL)
	if dState.State != "succeeded" || dState.Verify == nil || dState.Verify.Status != "passed" {
		t.Fatalf("expected dry-run verify passed, got %+v", dState)
	}
	if len(dState.Structured) != 2 {
		t.Fatalf("expected 2 structured metrics, got %+v", dState.Structured)
	}
	if dState.TargetDiff == nil || dState.TargetDiff.ToCreateFiles != 1 {
		t.Fatalf("expected target diff with 1 to_create file, got %+v", dState.TargetDiff)
	}
	if _, statErr := os.Stat(ghostDest); !os.IsNotExist(statErr) {
		t.Fatalf("dry-run must NOT create local destination directory %s", ghostDest)
	}

	// 3. Sanitized DRILL_REPORT.md must omit personal message bodies / names.
	repResp, err := client.Get(ts.URL + "/api/v1/drill/preview/report")
	if err != nil {
		t.Fatal(err)
	}
	var repJSON struct {
		Kind     string `json:"kind"`
		Markdown string `json:"markdown"`
	}
	if err := json.NewDecoder(repResp.Body).Decode(&repJSON); err != nil {
		t.Fatal(err)
	}
	repResp.Body.Close()
	if repResp.StatusCode != http.StatusOK || strings.Contains(repJSON.Markdown, "Hidden SMS Body") || strings.Contains(repJSON.Markdown, "Bob Tester") {
		t.Fatalf("unexpected or leaky report preview: status=%d md=%s", repResp.StatusCode, repJSON.Markdown)
	}

	// 4. On-demand in-memory preview for sms & contacts works while unlocked.
	smsResp, err := client.Get(ts.URL + "/api/v1/drill/preview/sms?seed=7")
	if err != nil {
		t.Fatal(err)
	}
	var smsPrev repo.StructuredPreview
	if err := json.NewDecoder(smsResp.Body).Decode(&smsPrev); err != nil {
		t.Fatal(err)
	}
	smsResp.Body.Close()
	if smsResp.StatusCode != http.StatusOK || !strings.Contains(smsPrev.Markdown, "Hidden SMS Body") {
		t.Fatalf("expected sms preview content, got status=%d prev=%+v", smsResp.StatusCode, smsPrev)
	}

	// 5. Locking vault clears drill state and blocks preview with 423 Locked.
	lockResp, err := client.Post(ts.URL+"/api/v1/vault/lock", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	lockResp.Body.Close()
	if lockResp.StatusCode != http.StatusOK {
		t.Fatalf("lock failed: %d", lockResp.StatusCode)
	}

	stAfter, err := client.Get(ts.URL + "/api/v1/drill/status")
	if err != nil {
		t.Fatal(err)
	}
	var cleared DrillJobState
	_ = json.NewDecoder(stAfter.Body).Decode(&cleared)
	stAfter.Body.Close()
	if cleared.State != "idle" || cleared.HasReport {
		t.Fatalf("expected drill state cleared after lock, got %+v", cleared)
	}

	lockedPrev, err := client.Get(ts.URL + "/api/v1/drill/preview/report")
	if err != nil {
		t.Fatal(err)
	}
	lockedPrev.Body.Close()
	if lockedPrev.StatusCode != http.StatusLocked {
		t.Fatalf("expected 423 Locked after vault lock, got %d", lockedPrev.StatusCode)
	}
}

func TestADBCleanupSandboxWhitelist(t *testing.T) {
	r := openTestRepo(t)
	stub := &stubRestoreADBRunner{
		devicesOut: "List of devices attached\nSER1\tdevice usb:1-1 model:Pixel\n",
	}
	srv := NewServer(r, "")
	srv.adbClient = adb.NewClientWithRunner(stub)
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// Unsafe path must be rejected with 400.
	badResp, err := client.Post(ts.URL+"/api/v1/adb/cleanup-sandbox", "application/json", strings.NewReader(`{"serial":"SER1","sandbox_dir":"/sdcard/DCIM"}`))
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsafe sandbox cleanup path, got %d", badResp.StatusCode)
	}

	// Valid sandbox path succeeds and triggers rm -rf.
	okResp, err := client.Post(ts.URL+"/api/v1/adb/cleanup-sandbox", "application/json", strings.NewReader(`{"serial":"SER1","sandbox_dir":"/sdcard/DroidShadow_TestRestore/snap123"}`))
	if err != nil {
		t.Fatal(err)
	}
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for valid sandbox cleanup, got %d", okResp.StatusCode)
	}
}

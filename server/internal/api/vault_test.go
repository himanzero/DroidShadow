package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"driodshadow/server/internal/chunker"
	"driodshadow/server/internal/crypto"
	"driodshadow/server/internal/repo"
)

func TestVaultLifecycleAPI(t *testing.T) {
	tmpRoot := t.TempDir()
	cfgPath := filepath.Join(tmpRoot, "cfg", "app.json")
	vaultPath := filepath.Join(tmpRoot, "MyVault.shadowrepo")

	// Isolate home directory so VaultManager defaults never inspect user's real home.
	t.Setenv("HOME", tmpRoot)

	vm, err := NewVaultManager(cfgPath)
	if err != nil {
		t.Fatalf("NewVaultManager failed: %v", err)
	}
	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("vault-test-salt!"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	vm.SetDefaultInitOptions(&repo.InitOptions{
		Chunker:     chunker.Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768},
		MaxPackSize: 1024 * 1024,
		KDFParams:   &kdf,
	})

	srv := NewServerWithOptions(nil, "", WithVaultManager(vm))
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// 1. Health reports vault_state=uninitialized; snapshots returns 423 Locked.
	var healthResp map[string]any
	doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/health", "", nil, http.StatusOK, &healthResp)
	if healthResp["vault_state"] != "uninitialized" {
		t.Fatalf("expected vault_state=uninitialized, got %v", healthResp["vault_state"])
	}

	var lockedErr map[string]string
	doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/snapshots", "", nil, http.StatusLocked, &lockedErr)
	if lockedErr["code"] != "vault_locked" {
		t.Fatalf("expected code=vault_locked, got %+v", lockedErr)
	}

	// 2. Inspect target path before init.
	var inspectResp struct {
		Path   string `json:"path"`
		Exists bool   `json:"exists"`
		IsRepo bool   `json:"is_repo"`
	}
	doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/vault/inspect?path="+url.QueryEscape(vaultPath), "", nil, http.StatusOK, &inspectResp)
	if inspectResp.IsRepo || inspectResp.Exists {
		t.Fatalf("expected non-existent path before init, got %+v", inspectResp)
	}

	// 3. Init vault via HTTP.
	var st VaultStatus
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/vault/init", "", map[string]any{
		"repo_path": vaultPath,
		"password":  "my-vault-pass",
	}, http.StatusOK, &st)
	if st.State != "unlocked" || st.CurrentRepoPath != vaultPath || st.RepoID == "" {
		t.Fatalf("unexpected status after init: %+v", st)
	}

	// Verify snapshots endpoint now succeeds and app.json persisted.
	var snapsResp struct {
		Snapshots []*repo.Snapshot `json:"snapshots"`
	}
	doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/snapshots", "", nil, http.StatusOK, &snapsResp)

	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("expected app.json to be persisted: %v", err)
	}
	var savedCfg AppConfig
	if err := json.Unmarshal(cfgBytes, &savedCfg); err != nil || savedCfg.LastRepoPath != vaultPath {
		t.Fatalf("unexpected app.json content: %s err=%v", string(cfgBytes), err)
	}

	// Duplicate init on same path returns 409 Conflict.
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/vault/init", "", map[string]any{
		"repo_path": vaultPath,
		"password":  "my-vault-pass",
	}, http.StatusConflict, nil)

	// 4. Lock vault -> state becomes "locked", snapshots returns 423.
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/vault/lock", "", nil, http.StatusOK, &st)
	if st.State != "locked" || !st.RepoExists {
		t.Fatalf("expected locked state after lock, got %+v", st)
	}
	doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/snapshots", "", nil, http.StatusLocked, nil)

	// 5. Wrong passphrase returns 400 (code=invalid_password), NOT 401.
	var badPwResp map[string]string
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/vault/unlock", "", map[string]any{
		"repo_path": vaultPath,
		"password":  "wrong-pass",
	}, http.StatusBadRequest, &badPwResp)
	if badPwResp["code"] != "invalid_password" {
		t.Fatalf("expected code=invalid_password, got %+v", badPwResp)
	}

	// 6. Unlock with correct passphrase -> state="unlocked".
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/vault/unlock", "", map[string]any{
		"repo_path": vaultPath,
		"password":  "my-vault-pass",
	}, http.StatusOK, &st)
	if st.State != "unlocked" || st.RepoID == "" {
		t.Fatalf("expected unlocked state, got %+v", st)
	}
	doJSONReq(t, client, http.MethodGet, ts.URL+"/api/v1/snapshots", "", nil, http.StatusOK, &snapsResp)
}

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"droidshadow/server/internal/chunker"
	"droidshadow/server/internal/crypto"
	"droidshadow/server/internal/repo"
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

func TestSystemShutdownEndpoint(t *testing.T) {
	tmpRoot := t.TempDir()
	t.Setenv("HOME", tmpRoot)

	// 1. Disabled by default: health reports can_shutdown=false, POST returns 403.
	vmDisabled, err := NewVaultManager(filepath.Join(tmpRoot, "cfg1.json"))
	if err != nil {
		t.Fatalf("NewVaultManager failed: %v", err)
	}
	srvDisabled := NewServerWithOptions(nil, "", WithVaultManager(vmDisabled))
	defer srvDisabled.Close()

	tsDisabled := httptest.NewServer(srvDisabled.Handler())
	defer tsDisabled.Close()

	var h1 map[string]any
	doJSONReq(t, tsDisabled.Client(), http.MethodGet, tsDisabled.URL+"/api/v1/health", "", nil, http.StatusOK, &h1)
	if can, _ := h1["can_shutdown"].(bool); can {
		t.Fatalf("expected can_shutdown=false by default, got %v", h1["can_shutdown"])
	}

	var errBody map[string]string
	doJSONReq(t, tsDisabled.Client(), http.MethodPost, tsDisabled.URL+"/api/v1/system/shutdown", "", nil, http.StatusForbidden, &errBody)
	if errBody["code"] != "shutdown_disabled" {
		t.Fatalf("expected code=shutdown_disabled, got %+v", errBody)
	}

	// 2. Enabled via WithShutdownFunc: health reports can_shutdown=true, POST triggers callback.
	vmEnabled, err := NewVaultManager(filepath.Join(tmpRoot, "cfg2.json"))
	if err != nil {
		t.Fatalf("NewVaultManager failed: %v", err)
	}
	doneCh := make(chan struct{})
	srvEnabled := NewServerWithOptions(nil, "", WithVaultManager(vmEnabled), WithShutdownFunc(func() {
		close(doneCh)
	}))
	defer srvEnabled.Close()

	tsEnabled := httptest.NewServer(srvEnabled.Handler())
	defer tsEnabled.Close()

	var h2 map[string]any
	doJSONReq(t, tsEnabled.Client(), http.MethodGet, tsEnabled.URL+"/api/v1/health", "", nil, http.StatusOK, &h2)
	if can, _ := h2["can_shutdown"].(bool); !can {
		t.Fatalf("expected can_shutdown=true when configured, got %v", h2["can_shutdown"])
	}

	var resp map[string]string
	doJSONReq(t, tsEnabled.Client(), http.MethodPost, tsEnabled.URL+"/api/v1/system/shutdown", "", nil, http.StatusOK, &resp)
	if resp["status"] != "shutting_down" {
		t.Fatalf("unexpected shutdown response: %+v", resp)
	}

	select {
	case <-doneCh:
	case <-time.After(time.Second):
		t.Fatalf("expected shutdown callback to be invoked within 1s")
	}
}

func TestVaultRemoveRecent(t *testing.T) {
	tmpRoot := t.TempDir()
	cfgPath := filepath.Join(tmpRoot, "app.json")
	repo1 := filepath.Join(tmpRoot, "v1.shadowrepo")
	repo2 := filepath.Join(tmpRoot, "v2.shadowrepo")

	vm, err := NewVaultManager(cfgPath)
	if err != nil {
		t.Fatalf("NewVaultManager failed: %v", err)
	}
	srv := NewServerWithOptions(nil, "", WithVaultManager(vm))
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	var st VaultStatus
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/vault/init", "", map[string]string{
		"repo_path": repo1,
		"password":  "pw1",
	}, http.StatusOK, &st)
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/vault/init", "", map[string]string{
		"repo_path": repo2,
		"password":  "pw2",
	}, http.StatusOK, &st)
	doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/vault/lock", "", nil, http.StatusOK, &st)

	if len(st.RecentRepos) != 2 {
		t.Fatalf("expected 2 recent repos, got %+v", st.RecentRepos)
	}

	// Remove repo2 from recent_repos via DELETE /api/v1/vault/recent.
	doJSONReq(t, ts.Client(), http.MethodDelete, ts.URL+"/api/v1/vault/recent", "", map[string]string{
		"repo_path": repo2,
	}, http.StatusOK, &st)

	if len(st.RecentRepos) != 1 || st.RecentRepos[0] != repo1 {
		t.Fatalf("expected only %s in recent_repos, got %+v", repo1, st.RecentRepos)
	}
	if st.CurrentRepoPath != repo1 {
		t.Fatalf("expected current_repo_path to fall back to %s, got %s", repo1, st.CurrentRepoPath)
	}

	// Ensure disk files of repo2 were NOT deleted.
	if _, err := os.Stat(filepath.Join(repo2, "config.json")); err != nil {
		t.Fatalf("expected repo2 config.json on disk to remain untouched: %v", err)
	}
}

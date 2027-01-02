// Package api implements the DroidShadow HTTP backup and restore protocol.
package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/chunker"
	"droidshadow/server/internal/crypto"
	"droidshadow/server/internal/repo"
	"droidshadow/server/internal/tlsauth"
)

const (
	maxJSONRequestBytes  int64 = 16 * 1024 * 1024
	maxStructuredBytes   int64 = 128 * 1024 * 1024
	blake3HexLen               = 64
	maxStructuredKindLen       = 64
)

// ServerOption configures optional dependencies on Server.
type ServerOption func(*Server)

// WithADBClient injects a custom adb.Client (useful for tests or custom adb paths).
func WithADBClient(c *adb.Client) ServerOption {
	return func(s *Server) {
		s.adbClient = c
	}
}

// WithVaultManager configures a dynamic VaultManager for Web UI setup/unlock/lock workflows.
func WithVaultManager(vm *VaultManager) ServerOption {
	return func(s *Server) {
		s.vault = vm
	}
}

// WithShutdownFunc enables POST /api/v1/system/shutdown to trigger graceful server exit.
func WithShutdownFunc(fn func()) ServerOption {
	return func(s *Server) {
		s.shutdownFn = fn
	}
}

// WithTLSAuth configures the mTLS CA/pairing manager and advertised LAN TLS port.
func WithTLSAuth(mgr *tlsauth.Manager, tlsPort int) ServerOption {
	return func(s *Server) {
		s.tlsAuth = mgr
		s.tlsPort = tlsPort
	}
}

// WithDataDir configures the directory for server-side runtime config files such as excludes.json.
func WithDataDir(dir string) ServerOption {
	return func(s *Server) {
		s.dataDir = strings.TrimSpace(dir)
	}
}

// Server exposes the DroidShadow v1 HTTP API over a Repository or VaultManager.
type Server struct {
	vault     *VaultManager
	sessions  *SessionManager
	authToken string
	dataDir   string
	handler   http.Handler

	shutdownFn   func()
	shutdownOnce sync.Once

	tlsAuth *tlsauth.Manager
	tlsPort int

	adbClient              *adb.Client
	resolvedADBMu          sync.Mutex
	resolvedADBClient      *adb.Client
	adbMu                  sync.Mutex
	adbState               ADBBackupState
	adbCancel              context.CancelFunc
	adbWG                  sync.WaitGroup
	hybridProgressLastEmit time.Time

	activeHybridMu          sync.Mutex
	activeHybridSession     *Session
	hybridHandshakeTimeout  time.Duration
	hybridInactivityTimeout time.Duration

	restoreMu     sync.Mutex
	restoreState  RestoreJobState
	restoreCancel context.CancelFunc
	restoreWG     sync.WaitGroup

	drillMu       sync.Mutex
	drillState    DrillJobState
	drillReportMD string
	drillCancel   context.CancelFunc
	drillWG       sync.WaitGroup

	restoreFilterMu sync.Mutex
	restoreFilters  map[string]restoreFilterEntry

	hub          *sseHub
	sseStop      chan struct{}
	sseCloseOnce sync.Once
	sseWG        sync.WaitGroup

	wirelessMu       sync.Mutex
	wirelessState    WirelessSyncState
	wirelessLastEmit time.Time

	reverseWatchdogMu     sync.Mutex
	reverseWatchdogCancel context.CancelFunc
	reverseWatchdogWG     sync.WaitGroup

	staleWifiMu    sync.Mutex
	staleWifiFails map[string]int
	wifiVerified   map[string]bool
	wifiInfo       map[string]adb.DeviceInfo

	excludesMu    sync.Mutex
	prefsMu       sync.Mutex
	agentPolicyMu sync.Mutex

	mdnsReachable      func(addr string) bool
	mdnsSystemProbe    func(ctx context.Context) bool
	connectTCPProbe    func(addr string) tcpProbeOutcome
	adbLogTLSCheck     func(addr string) bool
	adbKeyMu           sync.Mutex
	adbKeyPubPath      string
	adbRestartMu       sync.Mutex
	lastADBMdnsRestart time.Time
}

type restoreFilterEntry struct {
	SnapshotID string
	RecordIDs  map[string]map[string]struct{}
	ExpiresAt  time.Time
}

func defaultDataDir() string {
	if env := strings.TrimSpace(os.Getenv("DROIDSHADOW_DATA_DIR")); env != "" {
		return env
	}
	if testing.Testing() {
		return filepath.Join(os.TempDir(), "droidshadow-test-data")
	}
	if cwd, err := os.Getwd(); err == nil {
		if found := findRepoDataDir(cwd); found != "" {
			return found
		}
		if _, err := os.Stat(filepath.Join(cwd, "data")); err == nil {
			return filepath.Join(cwd, "data")
		}
	}
	if exe, err := os.Executable(); err == nil {
		if found := findRepoDataDir(filepath.Dir(exe)); found != "" {
			return found
		}
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "DroidShadow", "data")
	}
	return "data"
}

func findRepoDataDir(start string) string {
	dir := filepath.Clean(start)
	for i := 0; i < 6; i++ {
		if _, err := os.Stat(filepath.Join(dir, "server", "go.mod")); err == nil {
			return filepath.Join(dir, "data")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// NewServer constructs an API Server backed by r. If authToken is non-empty,
// all /api/v1/* endpoints except /api/v1/health require Authorization: Bearer <token>.
func NewServer(r *repo.Repo, authToken string) *Server {
	return NewServerWithOptions(r, authToken)
}

// NewServerWithOptions constructs an API Server with optional configuration.
func NewServerWithOptions(r *repo.Repo, authToken string, opts ...ServerOption) *Server {
	s := &Server{
		sessions:     NewSessionManager(),
		authToken:    authToken,
		adbState:       ADBBackupState{State: "idle"},
		restoreState:   RestoreJobState{State: "idle"},
		drillState:     DrillJobState{State: "idle"},
		wirelessState:  WirelessSyncState{State: "idle"},
		staleWifiFails: make(map[string]int),
		wifiVerified:   make(map[string]bool),
		wifiInfo:       make(map[string]adb.DeviceInfo),
		hub:            newSSEHub(),
		sseStop:        make(chan struct{}),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.dataDir == "" {
		s.dataDir = defaultDataDir()
	}
	if s.vault == nil {
		s.vault = NewVaultManagerWithRepo(r, "")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/events", s.handleEventsSSE)
	mux.HandleFunc("GET /api/v1/vault/status", s.handleVaultStatus)
	mux.HandleFunc("GET /api/v1/vault/inspect", s.handleVaultInspect)
	mux.HandleFunc("POST /api/v1/vault/init", s.handleVaultInit)
	mux.HandleFunc("POST /api/v1/vault/unlock", s.handleVaultUnlock)
	mux.HandleFunc("POST /api/v1/vault/lock", s.handleVaultLock)
	mux.HandleFunc("DELETE /api/v1/vault/recent", s.handleVaultRecentRemove)
	mux.HandleFunc("POST /api/v1/vault/gc", s.handleVaultGC)
	mux.HandleFunc("POST /api/v1/vault/verify", s.handleVaultVerify)
	mux.HandleFunc("POST /api/v1/sessions/start", s.handleSessionStart)
	mux.HandleFunc("POST /api/v1/sessions/{id}/hybrid/ack", s.handleHybridAck)
	mux.HandleFunc("POST /api/v1/sessions/{id}/hybrid/decline", s.handleHybridDecline)
	mux.HandleFunc("POST /api/v1/sessions/{id}/hybrid/complete", s.handleHybridComplete)
	mux.HandleFunc("POST /api/v1/sessions/{id}/manifest", s.handleSessionManifest)
	mux.HandleFunc("POST /api/v1/chunks/exists", s.handleChunksExists)
	mux.HandleFunc("PUT /api/v1/chunks/{hash}", s.handleChunkPut)
	mux.HandleFunc("POST /api/v1/sessions/{id}/files", s.handleSessionFiles)
	mux.HandleFunc("POST /api/v1/sessions/{id}/structured/{kind}", s.handleStructuredPut)
	mux.HandleFunc("POST /api/v1/sessions/{id}/commit", s.handleSessionCommit)
	mux.HandleFunc("GET /api/v1/snapshots", s.handleSnapshotsList)
	mux.HandleFunc("GET /api/v1/snapshots/{id}", s.handleSnapshotGet)
	mux.HandleFunc("DELETE /api/v1/snapshots/{id}", s.handleSnapshotDelete)
	mux.HandleFunc("POST /api/v1/snapshots/{id}/restore", s.handleSnapshotRestore)
	mux.HandleFunc("POST /api/v1/snapshots/{id}/dry-run", s.handleSnapshotDryRun)
	mux.HandleFunc("POST /api/v1/snapshots/{id}/zip", s.handleSnapshotZip)
	mux.HandleFunc("GET /api/v1/restore/status", s.handleRestoreStatus)
	mux.HandleFunc("POST /api/v1/restore/cancel", s.handleRestoreCancel)
	mux.HandleFunc("GET /api/v1/drill/status", s.handleDrillStatus)
	mux.HandleFunc("POST /api/v1/drill/cancel", s.handleDrillCancel)
	mux.HandleFunc("POST /api/v1/drill/clear", s.handleDrillClear)
	mux.HandleFunc("GET /api/v1/drill/preview/{kind}", s.handleDrillPreviewGet)
	mux.HandleFunc("POST /api/v1/adb/cleanup-sandbox", s.handleADBCleanupSandbox)
	mux.HandleFunc("GET /api/v1/snapshots/{id}/file", s.handleSnapshotFileGet)
	mux.HandleFunc("GET /api/v1/snapshots/{id}/structured/{kind}", s.handleSnapshotStructuredGet)
	mux.HandleFunc("GET /api/v1/snapshots/{id}/homescreen/{index}", s.handleSnapshotHomescreenGet)
	mux.HandleFunc("GET /api/v1/adb/devices", s.handleADBDevices)
	mux.HandleFunc("GET /api/v1/adb/device-identity", s.handleADBDeviceIdentity)
	mux.HandleFunc("GET /api/v1/adb/screen-state", s.handleADBScreenState)
	mux.HandleFunc("GET /api/v1/adb/mdns", s.handleADBMDNS)
	mux.HandleFunc("POST /api/v1/adb/pair", s.handleADBPair)
	mux.HandleFunc("POST /api/v1/adb/connect", s.handleADBConnect)
	mux.HandleFunc("POST /api/v1/adb/disconnect", s.handleADBDisconnect)
	mux.HandleFunc("POST /api/v1/adb/restart-server", s.handleADBRestartServer)
	mux.HandleFunc("POST /api/v1/adb/install-companion", s.handleADBInstallCompanion)
	mux.HandleFunc("POST /api/v1/adb/sync-companion", s.handleADBSyncCompanion)
	mux.HandleFunc("POST /api/v1/adb/restore-companion", s.handleADBRestoreCompanion)
	mux.HandleFunc("POST /api/v1/adb/backup", s.handleADBBackupStart)
	mux.HandleFunc("POST /api/v1/adb/backup/cancel", s.handleADBBackupCancel)
	mux.HandleFunc("GET /api/v1/adb/backup/status", s.handleADBBackupStatus)
	mux.HandleFunc("GET /api/v1/adb/excludes", s.handleADBExcludesGet)
	mux.HandleFunc("PUT /api/v1/adb/excludes", s.handleADBExcludesPut)
	mux.HandleFunc("GET /api/v1/adb/prefs", s.handleADBPrefsGet)
	mux.HandleFunc("PUT /api/v1/adb/prefs", s.handleADBPrefsPut)
	mux.HandleFunc("POST /api/v1/pair/start", s.handlePairStart)
	mux.HandleFunc("POST /api/v1/pair/exchange", s.handlePairExchange)
	mux.HandleFunc("GET /api/v1/pair/devices", s.handlePairDevices)
	mux.HandleFunc("DELETE /api/v1/pair/devices/{id}", s.handlePairRevoke)
	mux.HandleFunc("GET /api/v1/agent/policy", s.handleAgentPolicyGet)
	mux.HandleFunc("PUT /api/v1/agent/policy", s.handleAgentPolicyPut)
	mux.HandleFunc("GET /api/v1/agent/config", s.handleAgentConfigGet)
	mux.HandleFunc("POST /api/v1/system/shutdown", s.handleSystemShutdown)

	s.handler = s.withAuth(mux)
	s.startADBDeviceWatcher()
	s.startStaleSyncWatcher()
	return s
}

// CloseSSE idempotently closes all active SSE client streams and stops SSE background watchers.
func (s *Server) CloseSSE() {
	s.sseCloseOnce.Do(func() {
		if s.sseStop != nil {
			close(s.sseStop)
		}
		if s.hub != nil {
			s.hub.closeAll()
		}
	})
	s.sseWG.Wait()
}

// Close cancels any active background ADB job, waits for completion, and closes owned repositories.
func (s *Server) Close() {
	s.CloseSSE()

	s.adbMu.Lock()
	cancel := s.adbCancel
	s.adbMu.Unlock()
	s.cancelActiveHybridSession()
	if cancel != nil {
		cancel()
	}
	s.adbWG.Wait()

	s.restoreMu.Lock()
	rCancel := s.restoreCancel
	s.restoreMu.Unlock()
	if rCancel != nil {
		rCancel()
	}
	s.restoreWG.Wait()

	s.drillMu.Lock()
	dCancel := s.drillCancel
	s.drillMu.Unlock()
	if dCancel != nil {
		dCancel()
	}
	s.drillWG.Wait()

	s.stopReverseTunnelWatchdog()

	if adbClient := s.currentADBClient(); adbClient != nil {
		killCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = adbClient.KillOwnedServer(killCtx)
		cancel()
	}

	if s.vault != nil {
		_ = s.vault.Close()
	}
}

func (s *Server) activeRepo() *repo.Repo {
	if s.vault == nil {
		return nil
	}
	return s.vault.ActiveRepo()
}

func (s *Server) requireRepo(w http.ResponseWriter) *repo.Repo {
	r := s.activeRepo()
	if r == nil {
		writeCodeError(w, http.StatusLocked, "vault is locked", "vault_locked")
		return nil
	}
	return r
}

// Handler returns the HTTP handler for this Server.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// isAuthorizedMTLS reports whether r arrived over verified LAN mTLS with a non-revoked
// client certificate, returning its SHA-256 DER fingerprint hex when authorized.
func (s *Server) isAuthorizedMTLS(r *http.Request) (string, bool) {
	if r == nil || r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 {
		return "", false
	}
	if s.tlsAuth == nil || !s.tlsAuth.IsCertAuthorized(r.TLS.PeerCertificates[0]) {
		return "", false
	}
	sum := sha256.Sum256(r.TLS.PeerCertificates[0].Raw)
	return hex.EncodeToString(sum[:]), true
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	if s.authToken == "" && s.tlsAuth == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			if r.Method == http.MethodPost && r.URL.Path == "/api/v1/pair/exchange" {
				next.ServeHTTP(w, r)
				return
			}
			if len(r.TLS.VerifiedChains) > 0 && s.tlsAuth != nil && s.tlsAuth.IsCertAuthorized(r.TLS.PeerCertificates[0]) {
				next.ServeHTTP(w, r)
				return
			}
			writeError(w, http.StatusUnauthorized, "missing or unauthorized client certificate")
			return
		}

		if s.authToken == "" {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/api/v1/health" {
			next.ServeHTTP(w, r)
			return
		}
		const prefix = "Bearer "
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, prefix) {
			writeError(w, http.StatusUnauthorized, "missing or invalid bearer token")
			return
		}
		provided := strings.TrimPrefix(auth, prefix)
		if subtle.ConstantTimeCompare([]byte(provided), []byte(s.authToken)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	st := s.vault.Status()
	canShutdown := s.shutdownFn != nil
	active := s.activeRepo()
	if active == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":         "ok",
			"version":        "0.4.1",
			"vault_state":    st.State,
			"can_shutdown":   canShutdown,
			"snapshots":      0,
			"chunks":         0,
			"cipher":         "aes-256-gcm",
			"kdf":            "argon2id",
			"hash_algorithm": "blake3",
		})
		return
	}

	snapCount, err := active.SnapshotCount()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"version":        "0.4.1",
		"vault_state":    st.State,
		"can_shutdown":   canShutdown,
		"repo_id":        active.RepoID(),
		"snapshots":      snapCount,
		"chunks":         active.ChunkCount(),
		"chunker":        active.Chunker().Config(),
		"cipher":         "aes-256-gcm",
		"kdf":            "argon2id",
		"hash_algorithm": "blake3",
	})
}

func (s *Server) handleSystemShutdown(w http.ResponseWriter, r *http.Request) {
	if s.shutdownFn == nil {
		writeCodeError(w, http.StatusForbidden, "remote shutdown is disabled on this server", "shutdown_disabled")
		return
	}
	if s.isADBBackupRunning() {
		writeCodeError(w, http.StatusConflict, "cannot shut down while an ADB backup is running", "backup_running")
		return
	}
	if s.isRestoreRunning() {
		writeCodeError(w, http.StatusConflict, "cannot shut down while a restore job is running", "restore_running")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "shutting_down"})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}

	s.shutdownOnce.Do(func() {
		fn := s.shutdownFn
		go func() {
			time.Sleep(120 * time.Millisecond)
			fn()
		}()
	})
}

func (s *Server) handleVaultStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.vault.Status())
}

func (s *Server) handleVaultInspect(w http.ResponseWriter, r *http.Request) {
	expanded, exists, isRepo, err := s.vault.InspectPath(r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":    expanded,
		"exists":  exists,
		"is_repo": isRepo,
	})
}

type vaultCredsReq struct {
	RepoPath string `json:"repo_path"`
	Password string `json:"password"`
}

func (s *Server) isADBBackupRunning() bool {
	s.adbMu.Lock()
	running := s.adbState.State == "running"
	s.adbMu.Unlock()
	return running
}

func (s *Server) resetADBState() {
	s.adbMu.Lock()
	s.adbState = ADBBackupState{State: "idle"}
	cp := copyADBState(s.adbState)
	s.adbMu.Unlock()
	s.publishEvent("adb_backup", cp)
}

func (s *Server) handleVaultInit(w http.ResponseWriter, r *http.Request) {
	if s.isADBBackupRunning() {
		writeCodeError(w, http.StatusConflict, "cannot switch vault while an ADB backup is running", "backup_running")
		return
	}
	if s.isRestoreRunning() {
		writeCodeError(w, http.StatusConflict, "cannot switch vault while a restore job is running", "restore_running")
		return
	}
	if s.isDrillRunning() {
		writeCodeError(w, http.StatusConflict, "cannot switch vault while a verify or dry-run job is running", "drill_running")
		return
	}
	var req vaultCredsReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.Password == "" {
		writeCodeError(w, http.StatusBadRequest, "passphrase is required", "password_required")
		return
	}
	st, err := s.vault.InitVault(req.RepoPath, req.Password, nil)
	if err != nil {
		if errors.Is(err, repo.ErrRepoExists) {
			writeCodeError(w, http.StatusConflict, "repository already exists", "repo_exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.resetADBState()
	s.resetRestoreState()
	s.resetDrillState()
	s.resetWirelessState()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleVaultUnlock(w http.ResponseWriter, r *http.Request) {
	if s.isADBBackupRunning() {
		writeCodeError(w, http.StatusConflict, "cannot switch vault while an ADB backup is running", "backup_running")
		return
	}
	if s.isRestoreRunning() {
		writeCodeError(w, http.StatusConflict, "cannot switch vault while a restore job is running", "restore_running")
		return
	}
	if s.isDrillRunning() {
		writeCodeError(w, http.StatusConflict, "cannot switch vault while a verify or dry-run job is running", "drill_running")
		return
	}
	var req vaultCredsReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.Password == "" {
		writeCodeError(w, http.StatusBadRequest, "passphrase is required", "password_required")
		return
	}
	st, err := s.vault.UnlockVault(req.RepoPath, req.Password)
	if err != nil {
		if errors.Is(err, crypto.ErrDecryptFailed) {
			writeCodeError(w, http.StatusBadRequest, "invalid passphrase", "invalid_password")
			return
		}
		if errors.Is(err, os.ErrNotExist) {
			writeCodeError(w, http.StatusNotFound, "repository not found", "repo_not_found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.resetADBState()
	s.resetRestoreState()
	s.resetDrillState()
	s.resetWirelessState()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleVaultLock(w http.ResponseWriter, r *http.Request) {
	if s.isADBBackupRunning() {
		writeCodeError(w, http.StatusConflict, "cannot lock vault while an ADB backup is running", "backup_running")
		return
	}
	if s.isRestoreRunning() {
		writeCodeError(w, http.StatusConflict, "cannot lock vault while a restore job is running", "restore_running")
		return
	}
	if s.isDrillRunning() {
		writeCodeError(w, http.StatusConflict, "cannot lock vault while a verify or dry-run job is running", "drill_running")
		return
	}
	st, err := s.vault.LockVault()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.resetADBState()
	s.resetRestoreState()
	s.resetDrillState()
	s.resetWirelessState()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleVaultRecentRemove(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.URL.Query().Get("path"))
	if target == "" && r.Body != nil {
		var req struct {
			RepoPath string `json:"repo_path"`
		}
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		target = strings.TrimSpace(req.RepoPath)
	}
	if target == "" {
		writeError(w, http.StatusBadRequest, "repo_path is required")
		return
	}
	st, err := s.vault.RemoveRecentRepo(target)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

type startSessionReq struct {
	DeviceID       string `json:"device_id"`
	DeviceModel    string `json:"device_model"`
	AndroidVersion string `json:"android_version"`
	LastSnapshotID string `json:"last_snapshot_id"`
}

type startSessionResp struct {
	SessionID     string         `json:"session_id"`
	RepoID        string         `json:"repo_id"`
	BaselineID    string         `json:"baseline_id,omitempty"`
	Chunker       chunker.Config `json:"chunker"`
	HashAlgorithm string         `json:"hash_algorithm"`
}

func (s *Server) handleSessionStart(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	var req startSessionReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if strings.TrimSpace(req.DeviceID) == "" {
		writeError(w, http.StatusBadRequest, "device_id is required")
		return
	}

	var baselineID string
	baselineFiles := make(map[string]repo.FileEntry)
	var baselineStructured map[string]repo.BlobRef
	var baselineHomescreen []repo.HomescreenPage
	var baselineSnap *repo.Snapshot
	if req.LastSnapshotID != "" {
		snap, err := active.GetSnapshot(req.LastSnapshotID)
		if err != nil {
			if errors.Is(err, repo.ErrSnapshotNotFound) {
				if req.LastSnapshotID != "latest" {
					writeError(w, http.StatusNotFound, "baseline snapshot not found")
					return
				}
			} else {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		} else {
			baselineSnap = snap
			baselineID = snap.ID
			for _, f := range snap.Files {
				baselineFiles[f.Path] = f
			}
			if len(snap.Structured) > 0 {
				baselineStructured = make(map[string]repo.BlobRef, len(snap.Structured))
				for k, ref := range snap.Structured {
					baselineStructured[k] = ref
				}
			}
			if len(snap.HomescreenPages) > 0 {
				baselineHomescreen = cloneHomescreenPages(snap.HomescreenPages)
			}
		}
	}

	inheritMissingSessionAssets(active, baselineSnap, req.DeviceID, &baselineStructured, &baselineHomescreen)

	sess, err := s.sessions.Create(req.DeviceID, req.DeviceModel, req.AndroidVersion, baselineID, baselineFiles, active.ChunkSeq())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sess.BaselineStructured = baselineStructured
	sess.BaselineHomescreenPages = baselineHomescreen

	s.emitWirelessStart(sess)

	writeJSON(w, http.StatusOK, startSessionResp{
		SessionID:     sess.ID,
		RepoID:        active.RepoID(),
		BaselineID:    baselineID,
		Chunker:       active.Chunker().Config(),
		HashAlgorithm: "blake3",
	})
}

func cloneHomescreenPages(pages []repo.HomescreenPage) []repo.HomescreenPage {
	if len(pages) == 0 {
		return nil
	}
	out := make([]repo.HomescreenPage, 0, len(pages))
	for _, p := range pages {
		cp := p
		if len(p.Chunks) > 0 {
			cp.Chunks = append([]string(nil), p.Chunks...)
		}
		out = append(out, cp)
	}
	return out
}

func inheritMissingSessionAssets(
	active *repo.Repo,
	baselineSnap *repo.Snapshot,
	reqDeviceID string,
	baselineStructured *map[string]repo.BlobRef,
	baselineHomescreen *[]repo.HomescreenPage,
) {
	_, hasApps := (*baselineStructured)["installed_apps"]
	hasHomescreen := len(*baselineHomescreen) > 0
	if hasApps && hasHomescreen {
		return
	}
	snaps, err := active.ListSnapshots()
	if err != nil {
		return
	}
	reqDeviceID = strings.TrimSpace(reqDeviceID)
	baselineDevID := ""
	if baselineSnap != nil {
		baselineDevID = strings.TrimSpace(baselineSnap.DeviceID)
	}
	for _, s := range snaps {
		if s.Incomplete {
			continue
		}
		sDevID := strings.TrimSpace(s.DeviceID)
		if sDevID == "" {
			continue
		}
		if sDevID != reqDeviceID && (baselineDevID == "" || sDevID != baselineDevID) {
			continue
		}
		if !hasApps {
			if ref, ok := s.Structured["installed_apps"]; ok {
				if *baselineStructured == nil {
					*baselineStructured = make(map[string]repo.BlobRef)
				}
				(*baselineStructured)["installed_apps"] = ref
				hasApps = true
			}
		}
		if !hasHomescreen && len(s.HomescreenPages) > 0 {
			*baselineHomescreen = cloneHomescreenPages(s.HomescreenPages)
			hasHomescreen = true
		}
		if hasApps && hasHomescreen {
			break
		}
	}
}

type manifestItem struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	MtimeNs int64  `json:"mtime_ns"`
	Mode    string `json:"mode"`
}

type manifestReq struct {
	Files []manifestItem `json:"files"`
}

type manifestResp struct {
	Unchanged  []string `json:"unchanged"`
	NeedUpload []string `json:"need_upload"`
}

func (s *Server) handleSessionManifest(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.loadMutableSession(w, r, r.PathValue("id"))
	if !ok {
		return
	}

	var req manifestReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	cleanedItems := make([]manifestItem, 0, len(req.Files))
	for _, f := range req.Files {
		cleaned, err := repo.ValidateRelPath(f.Path)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if sess.IsHybrid && isAndroidSandboxPath(cleaned) {
			// Phase B scoped Wi-Fi ADB owns Android/data and Android/obb authoritatively.
			continue
		}
		f.Path = cleaned
		cleanedItems = append(cleanedItems, f)
	}

	sess.mu.Lock()
	if sess.Committed {
		sess.mu.Unlock()
		writeError(w, http.StatusConflict, "session already committed")
		return
	}

	unchanged := make([]string, 0)
	needUpload := make([]string, 0)
	for _, f := range cleanedItems {
		if prev, exists := sess.BaselineFiles[f.Path]; exists && sameFileMetadata(prev, f) {
			if f.Mode != "" {
				prev.Mode = f.Mode
			}
			sess.Files[f.Path] = prev
			sess.Unchanged[f.Path] = true
			unchanged = append(unchanged, f.Path)
		} else {
			delete(sess.Unchanged, f.Path)
			needUpload = append(needUpload, f.Path)
		}
	}
	if sess.IsHybrid {
		sess.HybridFilesTotal = len(needUpload)
	}
	sess.mu.Unlock()

	if sess.IsHybrid {
		s.updateHybridADBProgress(sess, "hybrid_mtls", 0, len(needUpload), "", true)
	} else {
		s.emitWirelessManifest(sess, len(needUpload))
	}

	writeJSON(w, http.StatusOK, manifestResp{
		Unchanged:  unchanged,
		NeedUpload: needUpload,
	})
}

type chunksExistsReq struct {
	Hashes []string `json:"hashes"`
}

func (s *Server) handleChunksExists(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	var req chunksExistsReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	for _, h := range req.Hashes {
		if !isValidHexHash(h) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid blake3 hash %q", h))
			return
		}
	}
	missing := active.HasChunks(req.Hashes)
	if !s.touchActiveHybridIfMatches(r, 0, 0) {
		s.touchWirelessSync()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"missing": missing,
	})
}

func sameFileMetadata(prev repo.FileEntry, item manifestItem) bool {
	if prev.Size != item.Size {
		return false
	}
	if prev.MtimeNs == item.MtimeNs {
		return true
	}
	// ADB stat records second-level mtime (*1e9) whereas Android File.lastModified() includes
	// milliseconds (*1e6). Treat them as equal if either side has second precision and seconds match.
	const nsPerSec = int64(1_000_000_000)
	if prev.MtimeNs%nsPerSec == 0 || item.MtimeNs%nsPerSec == 0 {
		return prev.MtimeNs/nsPerSec == item.MtimeNs/nsPerSec
	}
	return false
}

func (s *Server) handleChunkPut(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	hash := strings.ToLower(r.PathValue("hash"))
	if !isValidHexHash(hash) {
		writeError(w, http.StatusBadRequest, "invalid chunk hash")
		return
	}

	maxSize := int64(active.Chunker().Config().MaxSize)
	r.Body = http.MaxBytesReader(w, r.Body, maxSize)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "chunk exceeds maximum size")
			return
		}
		writeError(w, http.StatusBadRequest, fmt.Sprintf("read chunk body: %v", err))
		return
	}

	stored, storedSize, err := active.PutChunk(hash, body)
	if err != nil {
		if errors.Is(err, repo.ErrCorruptData) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if !s.touchActiveHybridIfMatches(r, 1, int64(len(body))) {
		s.emitWirelessChunk(len(body))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"hash":        hash,
		"stored":      stored,
		"stored_size": storedSize,
		"raw_size":    len(body),
	})
}

type filesReq struct {
	Files []repo.FileEntry `json:"files"`
}

func (s *Server) handleSessionFiles(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	sess, ok := s.loadMutableSession(w, r, r.PathValue("id"))
	if !ok {
		return
	}

	var req filesReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	cleaned := make([]repo.FileEntry, len(req.Files))
	allChunks := make([]string, 0)
	for i, f := range req.Files {
		cleanPath, err := repo.ValidateRelPath(f.Path)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if sess.IsHybrid && isAndroidSandboxPath(cleanPath) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("sandbox path %q is owned by Phase B scoped ADB", cleanPath))
			return
		}
		f.Path = cleanPath
		normChunks := make([]string, len(f.Chunks))
		for j, ch := range f.Chunks {
			if !isValidHexHash(ch) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid chunk hash %q in file %q", ch, cleanPath))
				return
			}
			norm := strings.ToLower(ch)
			normChunks[j] = norm
			allChunks = append(allChunks, norm)
		}
		f.Chunks = normChunks
		cleaned[i] = f
	}

	if missing := active.HasChunks(allChunks); len(missing) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":   "missing chunks in repository",
			"missing": missing,
		})
		return
	}

	sess.mu.Lock()
	if sess.Committed {
		sess.mu.Unlock()
		writeError(w, http.StatusConflict, "session already committed")
		return
	}

	lastPath := ""
	for _, f := range cleaned {
		delete(sess.Unchanged, f.Path)
		sess.Files[f.Path] = f
		lastPath = f.Path
	}
	filesDone := len(sess.Files) - len(sess.Unchanged)
	filesTotal := sess.HybridFilesTotal
	if sess.IsHybrid && lastPath != "" {
		sess.HybridLastPath = lastPath
	}
	sess.mu.Unlock()

	if sess.IsHybrid {
		s.updateHybridADBProgress(sess, "hybrid_mtls", filesDone, filesTotal, lastPath, false)
	} else {
		s.emitWirelessFiles(sess, filesDone)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"recorded": len(cleaned),
	})
}

func (s *Server) handleStructuredPut(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	sess, ok := s.loadMutableSession(w, r, r.PathValue("id"))
	if !ok {
		return
	}

	kind := r.PathValue("kind")
	if !isValidKind(kind) {
		writeError(w, http.StatusBadRequest, "invalid structured dataset kind")
		return
	}
	if sess.IsHybrid && (kind == "device_info" || kind == "installed_apps") {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("structured dataset %q is owned by Phase B scoped ADB", kind))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxStructuredBytes)
	res, err := active.PutStream(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "structured payload exceeds limit")
			return
		}
		writeError(w, http.StatusBadRequest, fmt.Sprintf("store structured stream: %v", err))
		return
	}

	ref := repo.BlobRef{
		Name:        kind,
		Size:        res.TotalBytes,
		Chunks:      res.Chunks,
		ContentHash: res.ContentHash,
		UpdatedAt:   time.Now().UTC(),
	}

	sess.mu.Lock()
	if sess.Committed {
		sess.mu.Unlock()
		writeError(w, http.StatusConflict, "session already committed")
		return
	}
	sess.Structured[kind] = ref
	filesDone := len(sess.Files) - len(sess.Unchanged)
	filesTotal := sess.HybridFilesTotal
	sess.mu.Unlock()

	if sess.IsHybrid {
		s.updateHybridADBProgress(sess, "hybrid_mtls", filesDone, filesTotal, kind, true)
	} else {
		s.emitWirelessStructured(sess, res.TotalBytes)
	}

	writeJSON(w, http.StatusOK, ref)
}

type commitReq struct {
	Tags []string `json:"tags"`
}

// snapshotSummary returns a shallow copy of snap with the potentially multi-megabyte
// Files slice omitted, keeping all metadata, stats, structured refs, and homescreen pages.
func snapshotSummary(snap *repo.Snapshot) *repo.Snapshot {
	if snap == nil {
		return nil
	}
	cp := *snap
	cp.Files = nil
	return &cp
}

func (s *Server) handleSessionCommit(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	sess, ok := s.loadMutableSession(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if sess.IsHybrid {
		writeCodeError(w, http.StatusConflict, "managed hybrid sessions are committed by the PC orchestrator", "hybrid_managed_session")
		return
	}

	var req commitReq
	if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
	}

	snap, err := sess.Commit(active, req.Tags)
	if err != nil {
		if errors.Is(err, ErrSessionCommitted) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	summary := snapshotSummary(snap)
	s.emitWirelessCommit(sess, summary)
	s.publishEvent("snapshot_committed", summary)
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleSnapshotsList(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	snaps, err := active.ListSnapshots()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	includeFiles := r.URL.Query().Get("include_files") == "1" || strings.EqualFold(r.URL.Query().Get("include_files"), "true")
	out := snaps
	if !includeFiles {
		out = make([]*repo.Snapshot, len(snaps))
		for i, snap := range snaps {
			out[i] = snapshotSummary(snap)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"snapshots": out,
	})
}

func (s *Server) handleSnapshotGet(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	snap, err := active.GetSnapshot(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, repo.ErrSnapshotNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleSnapshotDelete(w http.ResponseWriter, r *http.Request) {
	if s.isADBBackupRunning() {
		writeCodeError(w, http.StatusConflict, "cannot delete snapshot while an ADB backup is running", "backup_running")
		return
	}
	if s.isRestoreRunning() {
		writeCodeError(w, http.StatusConflict, "cannot delete snapshot while a restore job is running", "restore_running")
		return
	}
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	id := r.PathValue("id")
	if err := active.DeleteSnapshot(id); err != nil {
		if errors.Is(err, repo.ErrSnapshotNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.publishEvent("snapshot_committed", map[string]any{"deleted": id})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": id})
}

func (s *Server) handleVaultGC(w http.ResponseWriter, r *http.Request) {
	if s.isADBBackupRunning() {
		writeCodeError(w, http.StatusConflict, "cannot run garbage collection while an ADB backup is running", "backup_running")
		return
	}
	if s.isRestoreRunning() {
		writeCodeError(w, http.StatusConflict, "cannot run garbage collection while a restore job is running", "restore_running")
		return
	}
	if s.isDrillRunning() {
		writeCodeError(w, http.StatusConflict, "cannot run garbage collection while a verify or dry-run job is running", "drill_running")
		return
	}
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	var req repo.GCOptions
	if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
	}

	report, err := active.GC(req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !req.DryRun {
		s.publishEvent("snapshot_committed", map[string]any{"gc": true})
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleSnapshotFileGet(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	relPath := r.URL.Query().Get("path")
	cleaned, err := repo.ValidateRelPath(relPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	snap, err := active.GetSnapshot(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, repo.ErrSnapshotNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	idx := sort.Search(len(snap.Files), func(i int) bool {
		return snap.Files[i].Path >= cleaned
	})
	var found *repo.FileEntry
	if idx < len(snap.Files) && snap.Files[idx].Path == cleaned {
		found = &snap.Files[idx]
	} else {
		// Fall back to linear scan in case a snapshot wasn't pre-sorted.
		for i := range snap.Files {
			if snap.Files[i].Path == cleaned {
				found = &snap.Files[i]
				break
			}
		}
	}
	if found == nil {
		writeError(w, http.StatusNotFound, "file not found in snapshot")
		return
	}

	contentType := "application/octet-stream"
	fileName := path.Base(found.Path)
	q := r.URL.Query()
	switch {
	case q.Get("download") == "1":
		if disp := mime.FormatMediaType("attachment", map[string]string{"filename": fileName}); disp != "" {
			w.Header().Set("Content-Disposition", disp)
		}
	case q.Get("inline") == "1":
		contentType = detectInlineMime(found.Path)
		if disp := mime.FormatMediaType("inline", map[string]string{"filename": fileName}); disp != "" {
			w.Header().Set("Content-Disposition", disp)
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.FormatInt(found.Size, 10))
	if err := active.ReadFileTo(*found, w); err != nil {
		// Headers already sent; log or stop cleanly.
		return
	}
}

func detectInlineMime(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".heic", ".heif":
		return "image/heic"
	case ".mp4":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".wav":
		return "audio/wav"
	case ".txt", ".log", ".md", ".csv":
		return "text/plain; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".pdf":
		return "application/pdf"
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return m
	}
	return "application/octet-stream"
}

func (s *Server) handleSnapshotStructuredGet(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	kind := r.PathValue("kind")
	if !isValidKind(kind) {
		writeError(w, http.StatusBadRequest, "invalid structured dataset kind")
		return
	}

	snap, err := active.GetSnapshot(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, repo.ErrSnapshotNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ref, ok := snap.Structured[kind]
	if !ok {
		writeError(w, http.StatusNotFound, "structured dataset not found in snapshot")
		return
	}

	filterID := strings.TrimSpace(r.URL.Query().Get("filter_id"))
	if filterID != "" {
		idSet, valid := s.lookupRestoreFilter(filterID, snap.ID, kind)
		if !valid {
			writeError(w, http.StatusNotFound, "restore filter not found or expired")
			return
		}
		if len(idSet) > 0 {
			var rawBuf bytes.Buffer
			if err := active.ReadChunksTo(ref.Chunks, ref.ContentHash, &rawBuf); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			filtered, err := filterStructuredRecordsByID(rawBuf.Bytes(), idSet)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Content-Length", strconv.Itoa(len(filtered)))
			_, _ = w.Write(filtered)
			return
		}
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.FormatInt(ref.Size, 10))
	_ = active.ReadChunksTo(ref.Chunks, ref.ContentHash, w)
}

func (s *Server) handleSnapshotHomescreenGet(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	idx, err := strconv.Atoi(strings.TrimSpace(r.PathValue("index")))
	if err != nil || idx < 0 {
		writeError(w, http.StatusBadRequest, "invalid homescreen page index")
		return
	}

	snap, err := active.GetSnapshot(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, repo.ErrSnapshotNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var found *repo.HomescreenPage
	for i := range snap.HomescreenPages {
		if snap.HomescreenPages[i].Index == idx {
			found = &snap.HomescreenPages[i]
			break
		}
	}
	if found == nil {
		writeError(w, http.StatusNotFound, "homescreen page not found in snapshot")
		return
	}

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.FormatInt(found.Size, 10))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_ = active.ReadChunksTo(found.Chunks, found.ContentHash, w)
}

func (s *Server) registerRestoreFilter(snapshotID string, recordIDs map[string]map[string]struct{}) string {
	var raw [12]byte
	_, _ = rand.Read(raw[:])
	id := "flt-" + hex.EncodeToString(raw[:])
	now := time.Now().UTC()

	s.restoreFilterMu.Lock()
	defer s.restoreFilterMu.Unlock()
	if s.restoreFilters == nil {
		s.restoreFilters = make(map[string]restoreFilterEntry)
	}
	for k, v := range s.restoreFilters {
		if now.After(v.ExpiresAt) {
			delete(s.restoreFilters, k)
		}
	}
	s.restoreFilters[id] = restoreFilterEntry{
		SnapshotID: snapshotID,
		RecordIDs:  recordIDs,
		ExpiresAt:  now.Add(30 * time.Minute),
	}
	return id
}

func (s *Server) lookupRestoreFilter(filterID, snapshotID, kind string) (map[string]struct{}, bool) {
	now := time.Now().UTC()
	s.restoreFilterMu.Lock()
	defer s.restoreFilterMu.Unlock()
	entry, ok := s.restoreFilters[filterID]
	if !ok {
		return nil, false
	}
	if now.After(entry.ExpiresAt) {
		delete(s.restoreFilters, filterID)
		return nil, false
	}
	if entry.SnapshotID != snapshotID {
		return nil, false
	}
	return entry.RecordIDs[kind], true
}

func filterStructuredRecordsByID(rawJSON []byte, idSet map[string]struct{}) ([]byte, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(rawJSON, &items); err != nil {
		return nil, fmt.Errorf("decode structured array: %w", err)
	}
	out := make([]json.RawMessage, 0, len(idSet))
	for _, item := range items {
		var meta struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(item, &meta); err != nil {
			continue
		}
		if _, match := idSet[meta.ID]; match {
			out = append(out, item)
		}
	}
	return json.Marshal(out)
}

func (s *Server) touchActiveHybridIfMatches(r *http.Request, chunksDelta int, bytesDelta int64) bool {
	sess := s.getActiveHybridSession()
	if sess == nil {
		return false
	}
	certFP, ok := s.isAuthorizedMTLS(r)
	if !ok {
		return false
	}
	sess.mu.Lock()
	matches := sess.IsHybrid && sess.HybridState == "active" && sess.PinnedCertFP != "" && sess.PinnedCertFP == certFP
	sess.mu.Unlock()
	if !matches {
		return false
	}
	filesDone, filesTotal, lastPath, active := sess.TouchHybridActivity(chunksDelta, bytesDelta)
	if active && chunksDelta > 0 {
		s.updateHybridADBProgress(sess, "hybrid_mtls", filesDone, filesTotal, lastPath, false)
	}
	return true
}

func (s *Server) loadMutableSession(w http.ResponseWriter, r *http.Request, id string) (*Session, bool) {
	sess, err := s.sessions.Get(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return nil, false
	}
	sess.mu.Lock()
	committed := sess.Committed
	isHybrid := sess.IsHybrid
	hybridState := sess.HybridState
	pinnedFP := sess.PinnedCertFP
	sess.mu.Unlock()

	if isHybrid {
		certFP, ok := s.isAuthorizedMTLS(r)
		if !ok {
			writeCodeError(w, http.StatusUnauthorized, "authenticated LAN mTLS client certificate is required for hybrid sync", "mtls_required")
			return nil, false
		}
		if hybridState == "canceled" || hybridState == "declined" || hybridState == "expired" || hybridState == "completed" {
			writeCodeError(w, http.StatusConflict, "hybrid session is no longer active", "session_canceled")
			return nil, false
		}
		if hybridState != "active" {
			writeCodeError(w, http.StatusConflict, "hybrid session not acknowledged", "hybrid_not_active")
			return nil, false
		}
		if pinnedFP == "" || pinnedFP != certFP {
			writeCodeError(w, http.StatusForbidden, "client certificate does not match pinned hybrid session peer", "cert_mismatch")
			return nil, false
		}
	}

	if committed {
		writeError(w, http.StatusConflict, "session already committed")
		return nil, false
	}
	sess.Touch()
	return sess, true
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONRequestBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func decodeOptionalJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONRequestBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	return json.Unmarshal(data, dst)
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeCodeError(w http.ResponseWriter, status int, msg, code string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}

func isValidHexHash(s string) bool {
	if len(s) != blake3HexLen {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func isValidKind(kind string) bool {
	if len(kind) == 0 || len(kind) > maxStructuredKindLen {
		return false
	}
	for i := 0; i < len(kind); i++ {
		c := kind[i]
		isLower := c >= 'a' && c <= 'z'
		isUpper := c >= 'A' && c <= 'Z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isUpper && !isDigit && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"droidshadow/server/internal/repo"
)

const maxRecentRepos = 6

// AppConfig stores persistent desktop preferences such as the last opened vault path.
type AppConfig struct {
	LastRepoPath string   `json:"last_repo_path,omitempty"`
	RecentRepos  []string `json:"recent_repos,omitempty"`
}

// VaultStatus describes the active repository lifecycle state for the Web UI.
type VaultStatus struct {
	State           string   `json:"state"`
	DefaultRepoPath string   `json:"default_repo_path"`
	CurrentRepoPath string   `json:"current_repo_path"`
	RecentRepos     []string `json:"recent_repos"`
	RepoExists      bool     `json:"repo_exists"`
	RepoID          string   `json:"repo_id,omitempty"`
}

// DefaultAppConfigPath returns the per-user DroidShadow desktop config file path.
func DefaultAppConfigPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("api: resolve user config dir: %w", err)
	}
	return filepath.Join(cfgDir, "DroidShadow", "app.json"), nil
}

// DefaultRepoPath returns the default vault directory under the user's home folder.
func DefaultRepoPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Clean("DroidShadowVault")
	}
	return filepath.Join(home, "DroidShadowVault")
}

// ExpandHomePath expands a leading "~" or "~/" into an absolute cleaned path.
func ExpandHomePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("repository path is required")
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		if trimmed == "~" {
			return filepath.Clean(home), nil
		}
		return filepath.Clean(filepath.Join(home, trimmed[2:])), nil
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

// IsInitializedRepo reports whether dir looks like an initialized DroidShadow repository.
func IsInitializedRepo(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	cfgInfo, err := os.Stat(filepath.Join(dir, "config.json"))
	if err != nil || cfgInfo.IsDir() {
		return false
	}
	keyInfo, err := os.Stat(filepath.Join(dir, "keys", "master.json"))
	if err != nil || keyInfo.IsDir() {
		return false
	}
	return true
}

// VaultManager coordinates runtime initialization, unlocking, switching, and locking of a Repository.
type VaultManager struct {
	mu              sync.RWMutex
	configPath      string
	defaultRepoPath string
	currentRepoPath string
	recentRepos     []string
	repo            *repo.Repo
	ownsRepo        bool
	initOpts        *repo.InitOptions
}

// NewVaultManager loads persisted config at configPath (optional) and prepares a locked/uninitialized VaultManager.
func NewVaultManager(configPath string) (*VaultManager, error) {
	defPath := DefaultRepoPath()
	vm := &VaultManager{
		configPath:      configPath,
		defaultRepoPath: defPath,
		currentRepoPath: defPath,
		recentRepos:     []string{},
	}

	if configPath != "" {
		raw, err := os.ReadFile(configPath)
		if err == nil {
			var cfg AppConfig
			if jsonErr := json.Unmarshal(raw, &cfg); jsonErr != nil {
				return nil, fmt.Errorf("api: decode app config %s: %w", configPath, jsonErr)
			}
			if cfg.LastRepoPath != "" {
				vm.currentRepoPath = cfg.LastRepoPath
			}
			vm.recentRepos = normalizeRecent(cfg.RecentRepos)
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("api: read app config %s: %w", configPath, err)
		}
	}

	return vm, nil
}

// NewVaultManagerWithRepo wraps an already-opened Repository (caller retains ownership for Close).
func NewVaultManagerWithRepo(r *repo.Repo, repoPath string) *VaultManager {
	defPath := DefaultRepoPath()
	curPath := defPath
	var recent []string
	if repoPath != "" {
		if expanded, err := ExpandHomePath(repoPath); err == nil {
			curPath = expanded
			recent = []string{expanded}
		}
	}
	return &VaultManager{
		defaultRepoPath: defPath,
		currentRepoPath: curPath,
		recentRepos:     recent,
		repo:            r,
		ownsRepo:        false,
	}
}

// SetDefaultInitOptions configures default InitOptions used when InitVault is called with nil opts.
func (vm *VaultManager) SetDefaultInitOptions(opts *repo.InitOptions) {
	vm.mu.Lock()
	vm.initOpts = opts
	vm.mu.Unlock()
}

// SetInitialPath sets the preferred path while locked/uninitialized without persisting config.
func (vm *VaultManager) SetInitialPath(rawPath string) error {
	expanded, err := ExpandHomePath(rawPath)
	if err != nil {
		return err
	}
	vm.mu.Lock()
	vm.currentRepoPath = expanded
	vm.mu.Unlock()
	return nil
}

// ActiveRepo returns the currently unlocked Repository or nil if locked/uninitialized.
func (vm *VaultManager) ActiveRepo() *repo.Repo {
	vm.mu.RLock()
	r := vm.repo
	vm.mu.RUnlock()
	return r
}

// Status returns a snapshot of the vault lifecycle state.
func (vm *VaultManager) Status() VaultStatus {
	vm.mu.RLock()
	defer vm.mu.RUnlock()
	return vm.statusLocked()
}

func (vm *VaultManager) statusLocked() VaultStatus {
	recent := append([]string(nil), vm.recentRepos...)
	if recent == nil {
		recent = []string{}
	}
	if vm.repo != nil {
		return VaultStatus{
			State:           "unlocked",
			DefaultRepoPath: vm.defaultRepoPath,
			CurrentRepoPath: vm.currentRepoPath,
			RecentRepos:     recent,
			RepoExists:      true,
			RepoID:          vm.repo.RepoID(),
		}
	}

	exists := IsInitializedRepo(vm.currentRepoPath)
	state := "uninitialized"
	if exists {
		state = "locked"
	}
	return VaultStatus{
		State:           state,
		DefaultRepoPath: vm.defaultRepoPath,
		CurrentRepoPath: vm.currentRepoPath,
		RecentRepos:     recent,
		RepoExists:      exists,
	}
}

// InspectPath checks whether rawPath exists on disk and whether it is an initialized DroidShadow vault.
func (vm *VaultManager) InspectPath(rawPath string) (expanded string, exists bool, isRepo bool, err error) {
	if strings.TrimSpace(rawPath) == "" {
		vm.mu.RLock()
		rawPath = vm.currentRepoPath
		vm.mu.RUnlock()
	}
	expanded, err = ExpandHomePath(rawPath)
	if err != nil {
		return "", false, false, err
	}
	_, statErr := os.Stat(expanded)
	exists = statErr == nil
	isRepo = IsInitializedRepo(expanded)
	return expanded, exists, isRepo, nil
}

// InitVault creates and unlocks a new encrypted repository at rawPath.
func (vm *VaultManager) InitVault(rawPath, password string, opts *repo.InitOptions) (VaultStatus, error) {
	if password == "" {
		return VaultStatus{}, errors.New("passphrase is required")
	}

	vm.mu.Lock()
	defer vm.mu.Unlock()

	target := strings.TrimSpace(rawPath)
	if target == "" {
		target = vm.defaultRepoPath
	}
	expanded, err := ExpandHomePath(target)
	if err != nil {
		return VaultStatus{}, err
	}

	useOpts := opts
	if useOpts == nil {
		useOpts = vm.initOpts
	}

	newRepo, err := repo.Init(expanded, password, useOpts)
	if err != nil {
		return VaultStatus{}, err
	}

	if vm.repo != nil && vm.ownsRepo {
		_ = vm.repo.Close()
	}
	vm.repo = newRepo
	vm.ownsRepo = true
	vm.currentRepoPath = expanded
	vm.recentRepos = prependUnique(vm.recentRepos, expanded, maxRecentRepos)
	_ = vm.saveConfigLocked()

	return vm.statusLocked(), nil
}

// UnlockVault opens an existing repository at rawPath (or CurrentRepoPath if empty) with password.
func (vm *VaultManager) UnlockVault(rawPath, password string) (VaultStatus, error) {
	if password == "" {
		return VaultStatus{}, errors.New("passphrase is required")
	}

	vm.mu.Lock()
	defer vm.mu.Unlock()

	target := strings.TrimSpace(rawPath)
	if target == "" {
		target = vm.currentRepoPath
	}
	expanded, err := ExpandHomePath(target)
	if err != nil {
		return VaultStatus{}, err
	}
	if !IsInitializedRepo(expanded) {
		return VaultStatus{}, fmt.Errorf("%w: %s", os.ErrNotExist, expanded)
	}

	opened, err := repo.Open(expanded, password)
	if err != nil {
		return VaultStatus{}, err
	}

	if vm.repo != nil && vm.ownsRepo {
		_ = vm.repo.Close()
	}
	vm.repo = opened
	vm.ownsRepo = true
	vm.currentRepoPath = expanded
	vm.recentRepos = prependUnique(vm.recentRepos, expanded, maxRecentRepos)
	_ = vm.saveConfigLocked()

	return vm.statusLocked(), nil
}

// LockVault closes the active repository while retaining CurrentRepoPath for fast re-unlocking.
func (vm *VaultManager) LockVault() (VaultStatus, error) {
	vm.mu.Lock()
	defer vm.mu.Unlock()

	var closeErr error
	if vm.repo != nil && vm.ownsRepo {
		closeErr = vm.repo.Close()
	}
	vm.repo = nil
	vm.ownsRepo = false
	return vm.statusLocked(), closeErr
}

// RemoveRecentRepo removes a path from the persisted recent_repos list without touching disk files.
func (vm *VaultManager) RemoveRecentRepo(rawPath string) (VaultStatus, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return VaultStatus{}, fmt.Errorf("repo_path is required")
	}
	expanded, err := ExpandHomePath(trimmed)
	if err != nil {
		expanded = trimmed
	}

	vm.mu.Lock()
	defer vm.mu.Unlock()

	filtered := make([]string, 0, len(vm.recentRepos))
	for _, rp := range vm.recentRepos {
		if rp == expanded || rp == trimmed {
			continue
		}
		filtered = append(filtered, rp)
	}
	vm.recentRepos = filtered

	if vm.repo == nil && (vm.currentRepoPath == expanded || vm.currentRepoPath == trimmed) {
		if len(vm.recentRepos) > 0 {
			vm.currentRepoPath = vm.recentRepos[0]
		} else {
			vm.currentRepoPath = ""
		}
	}

	if err := vm.saveConfigLocked(); err != nil {
		return VaultStatus{}, err
	}
	return vm.statusLocked(), nil
}

// Close releases any repository opened by VaultManager.
func (vm *VaultManager) Close() error {
	vm.mu.Lock()
	defer vm.mu.Unlock()

	var closeErr error
	if vm.repo != nil && vm.ownsRepo {
		closeErr = vm.repo.Close()
	}
	vm.repo = nil
	vm.ownsRepo = false
	return closeErr
}

func (vm *VaultManager) saveConfigLocked() error {
	if vm.configPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(vm.configPath), 0o700); err != nil {
		return err
	}
	cfg := AppConfig{
		LastRepoPath: vm.currentRepoPath,
		RecentRepos:  vm.recentRepos,
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(vm.configPath), ".appcfg-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, vm.configPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func normalizeRecent(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, it := range items {
		clean := strings.TrimSpace(it)
		if clean == "" {
			continue
		}
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
		if len(out) >= maxRecentRepos {
			break
		}
	}
	return out
}

func prependUnique(list []string, item string, limit int) []string {
	out := make([]string, 0, limit)
	out = append(out, item)
	for _, existing := range list {
		if existing == item || existing == "" {
			continue
		}
		out = append(out, existing)
		if len(out) >= limit {
			break
		}
	}
	return out
}

package launcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// RuntimeInfo records the active desktop/serve loopback endpoint so local CLI
// and MCP commands can attach automatically even when port fallback occurred.
// It never stores vault passphrases or authentication tokens.
type RuntimeInfo struct {
	URL       string    `json:"url"`
	PID       int       `json:"pid"`
	StartedAt time.Time `json:"started_at"`
}

// DefaultRuntimeFilePath returns os.UserConfigDir()/DroidShadow/runtime.json.
func DefaultRuntimeFilePath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("launcher: resolve user config dir: %w", err)
	}
	return filepath.Join(cfgDir, "DroidShadow", "runtime.json"), nil
}

// WriteRuntimeInfo atomically persists the active loopback URL to path (mode 0600).
func WriteRuntimeInfo(path string, info RuntimeInfo) error {
	if strings.TrimSpace(path) == "" {
		var err error
		path, err = DefaultRuntimeFilePath()
		if err != nil {
			return err
		}
	}
	if info.PID == 0 {
		info.PID = os.Getpid()
	}
	if info.StartedAt.IsZero() {
		info.StartedAt = time.Now().UTC()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ClearRuntimeInfo removes path if it belongs to expectedPID (or if expectedPID <= 0).
func ClearRuntimeInfo(path string, expectedPID int) {
	if strings.TrimSpace(path) == "" {
		var err error
		path, err = DefaultRuntimeFilePath()
		if err != nil {
			return
		}
	}
	if expectedPID > 0 {
		info, err := ReadRuntimeInfo(path)
		if err != nil || info.PID != expectedPID {
			return
		}
	}
	_ = os.Remove(path)
}

// ReadRuntimeInfo loads RuntimeInfo from path.
func ReadRuntimeInfo(path string) (RuntimeInfo, error) {
	if strings.TrimSpace(path) == "" {
		var err error
		path, err = DefaultRuntimeFilePath()
		if err != nil {
			return RuntimeInfo{}, err
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return RuntimeInfo{}, err
	}
	var info RuntimeInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return RuntimeInfo{}, err
	}
	if strings.TrimSpace(info.URL) == "" {
		return RuntimeInfo{}, errors.New("launcher: empty runtime url")
	}
	return info, nil
}

// NormalizeServerURL converts host:port or http(s)://... into a trimmed base URL without trailing slash.
func NormalizeServerURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return strings.TrimRight(s, "/")
	}
	return strings.TrimRight(BrowserURL(s), "/")
}

// IsHealthyURL probes a normalized base URL (e.g. http://127.0.0.1:8765) for /api/v1/health.
func IsHealthyURL(baseURL string, timeout time.Duration) bool {
	u := NormalizeServerURL(baseURL)
	if u == "" {
		return false
	}
	trimmed := strings.TrimPrefix(strings.TrimPrefix(u, "http://"), "https://")
	return IsHealthyInstance(trimmed, timeout)
}

// DiscoverRunningServer locates a healthy local DroidShadow server URL (no trailing slash).
// Priority: explicitAddr -> DROIDSHADOW_SERVER env -> runtimePath (runtime.json) -> 127.0.0.1:8765.
func DiscoverRunningServer(explicitAddr, runtimePath string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	candidates := make([]string, 0, 4)
	if u := NormalizeServerURL(explicitAddr); u != "" {
		candidates = append(candidates, u)
	} else if env := NormalizeServerURL(os.Getenv("DROIDSHADOW_SERVER")); env != "" {
		candidates = append(candidates, env)
	} else {
		if info, err := ReadRuntimeInfo(runtimePath); err == nil {
			if u := NormalizeServerURL(info.URL); u != "" {
				candidates = append(candidates, u)
			}
		}
		candidates = append(candidates, "http://127.0.0.1:8765")
	}

	checked := make([]string, 0, len(candidates))
	seen := make(map[string]struct{}, len(candidates))
	for _, cand := range candidates {
		if _, dup := seen[cand]; dup {
			continue
		}
		seen[cand] = struct{}{}
		checked = append(checked, cand)
		if IsHealthyURL(cand, timeout) {
			return cand, nil
		}
	}

	return "", fmt.Errorf("no running DroidShadow server found (checked %s); start DroidShadow desktop or `droidshadow serve` first", strings.Join(checked, ", "))
}

// IsEphemeralExecutable reports whether exePath looks like a transient `go run` or `go test` binary.
func IsEphemeralExecutable(exePath string) bool {
	if strings.TrimSpace(exePath) == "" {
		return false
	}
	slashed := strings.ToLower(filepath.ToSlash(filepath.Clean(exePath)))
	if strings.Contains(slashed, "/go-build") || strings.HasSuffix(slashed, ".test") || strings.HasSuffix(slashed, ".test.exe") {
		return true
	}
	tmpDir := strings.ToLower(filepath.ToSlash(filepath.Clean(os.TempDir())))
	if tmpDir != "" && tmpDir != "/" {
		if resolvedTmp, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
			resSlashed := strings.ToLower(filepath.ToSlash(filepath.Clean(resolvedTmp)))
			if strings.HasPrefix(slashed, resSlashed+"/") {
				return true
			}
		}
		if strings.HasPrefix(slashed, tmpDir+"/") {
			return true
		}
	}
	return false
}

// DefaultStableBinaryPath returns the fixed user-config path where a symlink
// to the active DroidShadow executable is maintained across app relocations.
func DefaultStableBinaryPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("launcher: resolve user config dir: %w", err)
	}
	name := "droidshadow"
	if runtime.GOOS == "windows" {
		name = "droidshadow.exe"
	}
	return filepath.Join(cfgDir, "DroidShadow", "bin", name), nil
}

// SyncStableBinaryLink updates stablePath to point to the real executable exePath
// (defaulting to os.Executable()) so MCP clients survive app directory moves.
// When exePath is an ephemeral `go run`/`go test` binary, existing valid stable links
// are preserved and never overwritten.
func SyncStableBinaryLink(exePath, stablePath string) (resolvedPath string, ephemeral bool, err error) {
	if strings.TrimSpace(exePath) == "" {
		exe, exeErr := os.Executable()
		if exeErr != nil || strings.TrimSpace(exe) == "" {
			return "droidshadow", false, exeErr
		}
		exePath = exe
	}
	if eval, eErr := filepath.EvalSymlinks(exePath); eErr == nil && eval != "" {
		exePath = eval
	}
	exePath = filepath.Clean(exePath)

	if strings.TrimSpace(stablePath) == "" {
		stablePath, err = DefaultStableBinaryPath()
		if err != nil {
			return exePath, IsEphemeralExecutable(exePath), err
		}
	}

	if IsEphemeralExecutable(exePath) {
		// Preserve an existing valid stable link if the user already installed a permanent binary.
		if target, lErr := filepath.EvalSymlinks(stablePath); lErr == nil && target != "" && !IsEphemeralExecutable(target) {
			if info, sErr := os.Stat(target); sErr == nil && !info.IsDir() {
				return stablePath, true, nil
			}
		}
		return exePath, true, nil
	}

	if err := os.MkdirAll(filepath.Dir(stablePath), 0o700); err != nil {
		return exePath, false, err
	}

	// Atomically replace symlink on POSIX; fall back cleanly on Windows if symlinks are disallowed.
	tmpLink := fmt.Sprintf("%s.tmp.%d", stablePath, os.Getpid())
	_ = os.Remove(tmpLink)
	if sErr := os.Symlink(exePath, tmpLink); sErr == nil {
		if rErr := os.Rename(tmpLink, stablePath); rErr == nil {
			return stablePath, false, nil
		}
		_ = os.Remove(tmpLink)
	}
	return exePath, false, nil
}

// RemoveStableBinaryLink removes the app-private stable symlink and its parent
// bin/ directory if empty. Safe to call repeatedly when already absent.
func RemoveStableBinaryLink(stablePath string) {
	if strings.TrimSpace(stablePath) == "" {
		var err error
		stablePath, err = DefaultStableBinaryPath()
		if err != nil {
			return
		}
	}
	_ = os.Remove(stablePath)
	_ = os.Remove(filepath.Dir(stablePath))
}

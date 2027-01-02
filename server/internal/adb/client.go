// Package adb provides USB ADB device discovery, remote filesystem scanning,
// structured metadata extraction, and zero-temp-disk streaming into DroidShadow.
package adb

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"droidshadow/server/internal/repo"
	"lukechampine.com/blake3"
)

const propSeparator = "__DS_SEP__"

// Runner abstracts adb command execution for testability.
type Runner interface {
	Run(ctx context.Context, args ...string) (stdout []byte, stderr []byte, err error)
	Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error)
}

// ExecRunner invokes the local adb binary via os/exec.
// It also tracks whether the local adb daemon was already listening before
// this runner first invoked adb, so owned daemons can be cleaned up on exit.
type ExecRunner struct {
	ADBPath string

	probeOnce         sync.Once
	serverPreexisting bool
	serverUsed        atomic.Bool
	probeFn           func(addr string) bool
}

// Run executes adb with args and captures stdout and stderr.
func (e *ExecRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	e.noteBeforeExec(args)
	cmd := exec.CommandContext(ctx, e.ADBPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// Stream starts adb with args and returns its stdout pipe alongside a wait/stderr finalizer.
func (e *ExecRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	e.noteBeforeExec(args)
	cmd := exec.CommandContext(ctx, e.ADBPath, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("adb: stdout pipe: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("adb: start %v: %w", args, err)
	}
	wait := func() ([]byte, error) {
		err := cmd.Wait()
		return stderr.Bytes(), err
	}
	return stdout, wait, nil
}

func (e *ExecRunner) isPortListening(addr string) bool {
	if e.probeFn != nil {
		return e.probeFn(addr)
	}
	conn, err := net.DialTimeout("tcp", addr, 150*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func adbServerAddress() string {
	port := "5037"
	if raw := strings.TrimSpace(os.Getenv("ANDROID_ADB_SERVER_PORT")); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && p >= 1 && p <= 65535 {
			port = strconv.Itoa(p)
		}
	}
	return net.JoinHostPort("127.0.0.1", port)
}

func isServerCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "version", "help", "kill-server":
		return false
	default:
		return true
	}
}

func (e *ExecRunner) noteBeforeExec(args []string) {
	if !isServerCommand(args) {
		return
	}
	e.probeOnce.Do(func() {
		e.serverPreexisting = e.isPortListening(adbServerAddress())
	})
	e.serverUsed.Store(true)
}

// KillOwnedServer stops the local adb daemon (`adb kill-server`) only if this
// runner invoked a server-using adb command and no adb daemon was already
// listening when it first did so.
func (e *ExecRunner) KillOwnedServer(ctx context.Context) (bool, error) {
	if !e.serverUsed.Load() || e.serverPreexisting {
		return false, nil
	}
	if !e.isPortListening(adbServerAddress()) {
		return false, nil
	}
	_, stderr, err := e.Run(ctx, "kill-server")
	if err != nil {
		return false, fmt.Errorf("adb kill-server: %w (stderr: %s)", err, strings.TrimSpace(string(stderr)))
	}
	return true, nil
}

// Device represents an entry reported by `adb devices -l`.
type Device struct {
	Serial      string `json:"serial"`
	State       string `json:"state"`
	Transport   string `json:"transport,omitempty"`
	Product     string `json:"product,omitempty"`
	Model       string `json:"model,omitempty"`
	DeviceName  string `json:"device,omitempty"`
	TransportID string `json:"transport_id,omitempty"`
}

// IsWirelessSerial reports whether an adb serial represents a Wi-Fi / TCP or mDNS endpoint.
func IsWirelessSerial(serial string) bool {
	s := strings.TrimSpace(serial)
	if s == "" {
		return false
	}
	if strings.Contains(s, "._tcp") {
		return true
	}
	if host, port, err := net.SplitHostPort(s); err == nil && host != "" && port != "" {
		return true
	}
	return strings.Contains(s, ":")
}

// IsHostPortSerial reports whether an adb serial is an explicit host:port TCP endpoint
// (which can be disconnected via `adb disconnect <host:port>`).
func IsHostPortSerial(serial string) bool {
	s := strings.TrimSpace(serial)
	if s == "" || strings.Contains(s, "._tcp") {
		return false
	}
	host, port, err := net.SplitHostPort(s)
	return err == nil && host != "" && port != ""
}

// ProbeDevice performs a lightweight shell roundtrip to verify the ADB transport is alive.
func (c *Client) ProbeDevice(ctx context.Context, serial string) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}
	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", "echo ok")
	if err != nil {
		msg := strings.TrimSpace(combineADBOutput(stdout, stderr))
		if msg != "" {
			return fmt.Errorf("adb probe %s: %s (%w)", cleanSerial, msg, err)
		}
		return fmt.Errorf("adb probe %s: %w", cleanSerial, err)
	}
	return nil
}

// DeviceInfo holds Android build properties queried via `getprop`.
type DeviceInfo struct {
	Serial         string `json:"serial"`
	HardwareSerial string `json:"hardware_serial,omitempty"`
	Manufacturer   string `json:"manufacturer,omitempty"`
	Model          string `json:"model,omitempty"`
	MarketName     string `json:"market_name,omitempty"`
	AndroidVersion string `json:"android_version,omitempty"`
	SDKInt         string `json:"sdk_int,omitempty"`
	Fingerprint    string `json:"fingerprint,omitempty"`
}

// InstalledApp describes a package reported by Android's package manager.
type InstalledApp struct {
	PackageName string `json:"package_name"`
	VersionCode string `json:"version_code,omitempty"`
	Installer   string `json:"installer,omitempty"`
	IsSystem    bool   `json:"is_system"`
}

// RemoteFile describes a regular file discovered on the Android device.
type RemoteFile struct {
	RelPath    string `json:"rel_path"`
	RemotePath string `json:"remote_path"`
	Size       int64  `json:"size"`
	MtimeNs    int64  `json:"mtime_ns"`
	Mode       string `json:"mode"`
}

// Client wraps ADB operations over a Runner.
type Client struct {
	runner Runner
}

// NewClient locates the adb binary (or uses adbPath if specified) and returns a Client.
// When adbPath is empty, it checks bundled locations relative to the running executable
// before falling back to the system PATH.
func NewClient(adbPath string) (*Client, error) {
	bin := strings.TrimSpace(adbPath)
	if bin == "" {
		if exePath, err := os.Executable(); err == nil {
			if resolvedExe, symErr := filepath.EvalSymlinks(exePath); symErr == nil {
				exePath = resolvedExe
			}
			if bundled := resolveADBBinaryInDir(filepath.Dir(exePath)); bundled != "" {
				bin = bundled
			}
		}
	}
	if bin == "" {
		resolved, err := exec.LookPath("adb")
		if err != nil {
			return nil, fmt.Errorf("adb binary not found next to executable or in PATH: %w", err)
		}
		bin = resolved
	}
	return &Client{runner: &ExecRunner{ADBPath: bin}}, nil
}

func resolveADBBinaryInDir(exeDir string) string {
	if strings.TrimSpace(exeDir) == "" {
		return ""
	}
	adbName := "adb"
	if runtime.GOOS == "windows" {
		adbName = "adb.exe"
	}
	candidates := []string{
		filepath.Join(exeDir, adbName),
		filepath.Join(exeDir, "bin", adbName),
		filepath.Join(exeDir, "platform-tools", adbName),
	}
	for _, cand := range candidates {
		if isUsableADBBinary(cand) {
			return cand
		}
	}
	return ""
}

func isUsableADBBinary(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

// NewClientWithRunner constructs a Client using a custom Runner.
func NewClientWithRunner(r Runner) *Client {
	return &Client{runner: r}
}

// BinaryPath returns the resolved adb executable path when backed by ExecRunner.
func (c *Client) BinaryPath() string {
	if c == nil {
		return ""
	}
	if er, ok := c.runner.(*ExecRunner); ok {
		return er.ADBPath
	}
	return ""
}

// DefaultExcludes returns default noisy/transient paths skipped during /sdcard scans.
func DefaultExcludes() []string {
	return []string{".thumbnails", "DCIM/.thumbnails", "*.tmp", ".[Cc]ache", "[Cc]ache"}
}

// ShellQuote wraps s in POSIX single quotes, escaping embedded single quotes safely.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ListDevices runs `adb devices -l` and parses attached targets.
func (c *Client) ListDevices(ctx context.Context) ([]Device, error) {
	stdout, stderr, err := c.runner.Run(ctx, "devices", "-l")
	if err != nil {
		return nil, fmt.Errorf("adb devices -l: %w (stderr: %s)", err, strings.TrimSpace(string(stderr)))
	}

	var devices []Device
	for _, rawLine := range strings.Split(string(stdout), "\n") {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if line == "" || strings.HasPrefix(line, "*") || strings.HasPrefix(line, "List of devices attached") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		transport := "usb"
		if IsWirelessSerial(fields[0]) {
			transport = "wifi"
		}
		d := Device{
			Serial:    fields[0],
			State:     fields[1],
			Transport: transport,
		}
		for _, kv := range fields[2:] {
			k, v, ok := strings.Cut(kv, ":")
			if !ok {
				continue
			}
			switch k {
			case "product":
				d.Product = v
			case "model":
				d.Model = v
			case "device":
				d.DeviceName = v
			case "transport_id":
				d.TransportID = v
			}
		}
		devices = append(devices, d)
	}
	sort.SliceStable(devices, func(i, j int) bool {
		return devices[i].Transport != "wifi" && devices[j].Transport == "wifi"
	})
	return devices, nil
}

// ResolveDevice selects a single authorized target device or returns an actionable error.
func (c *Client) ResolveDevice(ctx context.Context, preferredSerial string) (Device, error) {
	devices, err := c.ListDevices(ctx)
	if err != nil {
		return Device{}, err
	}

	if preferredSerial != "" {
		for _, d := range devices {
			if d.Serial == preferredSerial {
				if d.State != "device" {
					return Device{}, notReadyDeviceError(d)
				}
				return d, nil
			}
		}
		return Device{}, fmt.Errorf("device %q not found via adb", preferredSerial)
	}

	var ready []Device
	var notReady []Device
	for _, d := range devices {
		if d.State == "device" {
			ready = append(ready, d)
		} else {
			notReady = append(notReady, d)
		}
	}

	if len(ready) == 1 {
		return ready[0], nil
	}
	if len(ready) > 1 {
		var usbReady []Device
		for _, d := range ready {
			if d.Transport != "wifi" {
				usbReady = append(usbReady, d)
			}
		}
		if len(usbReady) == 1 {
			return usbReady[0], nil
		}
		serials := make([]string, len(ready))
		for i, d := range ready {
			serials[i] = d.Serial
		}
		return Device{}, fmt.Errorf("multiple devices attached (%s); specify --serial", strings.Join(serials, ", "))
	}

	if len(notReady) > 0 {
		return Device{}, notReadyDeviceError(notReady[0])
	}
	return Device{}, errors.New("no Android device detected via adb; connect USB cable and enable USB debugging")
}

func notReadyDeviceError(d Device) error {
	if d.State == "unauthorized" {
		return fmt.Errorf("device %s is unauthorized; unlock your phone and accept the USB debugging prompt", d.Serial)
	}
	return fmt.Errorf("device %s is not ready (state=%s)", d.Serial, d.State)
}

// GetDeviceInfo fetches manufacturer, model, market name, and Android OS properties in one shell call.
func (c *Client) GetDeviceInfo(ctx context.Context, serial string) (DeviceInfo, error) {
	props := []string{
		"ro.product.manufacturer",
		"ro.product.model",
		"ro.product.marketname",
		"ro.vendor.oplus.market.name",
		"ro.build.version.release",
		"ro.build.version.sdk",
		"ro.build.fingerprint",
		"ro.serialno",
		"ro.boot.serialno",
	}
	parts := make([]string, len(props))
	for i, p := range props {
		parts[i] = "getprop " + p
	}
	script := strings.Join(parts, "; echo "+propSeparator+"; ")

	stdout, stderr, err := c.runner.Run(ctx, "-s", serial, "shell", script)
	if err != nil {
		return DeviceInfo{}, fmt.Errorf("adb getprop: %w (stderr: %s)", err, strings.TrimSpace(string(stderr)))
	}

	clean := strings.ReplaceAll(string(stdout), "\r", "")
	vals := strings.Split(clean, propSeparator)
	get := func(idx int) string {
		if idx >= len(vals) {
			return ""
		}
		return strings.TrimSpace(vals[idx])
	}

	hwSerial := get(7)
	if hwSerial == "" || strings.EqualFold(hwSerial, "unknown") {
		hwSerial = get(8)
	}
	if strings.EqualFold(hwSerial, "unknown") {
		hwSerial = ""
	}

	info := DeviceInfo{
		Serial:         serial,
		HardwareSerial: hwSerial,
		Manufacturer:   get(0),
		Model:          get(1),
		MarketName:     get(3), // Prefer ColorOS/Oplus market name when present.
		AndroidVersion: get(4),
		SDKInt:         get(5),
		Fingerprint:    get(6),
	}
	if info.MarketName == "" {
		info.MarketName = get(2)
	}
	if info.MarketName == "" {
		info.MarketName = info.Model
	}
	return info, nil
}

// ListInstalledApps queries installed package inventory metadata without pulling APK binaries.
func (c *Client) ListInstalledApps(ctx context.Context, serial string, includeSystem bool) ([]InstalledApp, error) {
	args := []string{"-s", serial, "shell", "pm", "list", "packages", "-i", "--show-versioncode"}
	if !includeSystem {
		args = append(args, "-3")
	}

	stdout, stderr, err := c.runner.Run(ctx, args...)
	if err != nil && (len(bytes.TrimSpace(stdout)) == 0 || isUnknownOptionOutput(stdout, stderr)) {
		fallback := []string{"-s", serial, "shell", "pm", "list", "packages", "-i"}
		if !includeSystem {
			fallback = append(fallback, "-3")
		}
		stdout, stderr, err = c.runner.Run(ctx, fallback...)
	}
	if err != nil {
		return nil, fmt.Errorf("adb pm list packages: %w (stderr: %s)", err, strings.TrimSpace(string(stderr)))
	}

	var systemSet map[string]bool
	if includeSystem {
		sysOut, _, sysErr := c.runner.Run(ctx, "-s", serial, "shell", "pm", "list", "packages", "-s")
		if sysErr == nil {
			systemSet = make(map[string]bool)
			for _, rawLine := range strings.Split(string(sysOut), "\n") {
				line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
				if strings.HasPrefix(line, "package:") {
					pkg := strings.TrimPrefix(line, "package:")
					if pkg != "" {
						systemSet[pkg] = true
					}
				}
			}
		}
	}

	var apps []InstalledApp
	for _, rawLine := range strings.Split(string(stdout), "\n") {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if !strings.HasPrefix(line, "package:") {
			continue
		}
		var app InstalledApp
		for _, tok := range strings.Fields(line) {
			switch {
			case strings.HasPrefix(tok, "package:"):
				app.PackageName = strings.TrimPrefix(tok, "package:")
			case strings.HasPrefix(tok, "versionCode:"):
				app.VersionCode = strings.TrimPrefix(tok, "versionCode:")
			case strings.HasPrefix(tok, "installer="):
				inst := strings.TrimPrefix(tok, "installer=")
				if inst != "null" {
					app.Installer = inst
				}
			}
		}
		if app.PackageName == "" {
			continue
		}
		if systemSet != nil {
			app.IsSystem = systemSet[app.PackageName]
		}
		apps = append(apps, app)
	}

	sort.Slice(apps, func(i, j int) bool {
		return apps[i].PackageName < apps[j].PackageName
	})
	return apps, nil
}

func isUnknownOptionOutput(stdout, stderr []byte) bool {
	combined := strings.ToLower(string(stdout) + "\n" + string(stderr))
	return strings.Contains(combined, "unknown option") || strings.Contains(combined, "illegal") || strings.Contains(combined, "invalid option")
}

const scanEOFPrefix = "__DS_SCAN_EOF__:"

// ScanRemoteFiles enumerates regular files under remoteRoot and gathers size, mtime, and mode.
// Partial errors (such as restricted subdirectories yielding non-zero exit with stdout) are returned as warnings,
// while truncated output (missing completion marker), signal termination, or fatal ADB disconnects fail hard
// with a retryable error so truncated scans are never committed as complete snapshots.
func (c *Client) ScanRemoteFiles(ctx context.Context, serial, remoteRoot string, excludes []string) ([]RemoteFile, []string, error) {
	if strings.TrimSpace(remoteRoot) == "" {
		remoteRoot = "/sdcard"
	}
	cleanRoot := path.Clean(remoteRoot)
	scanTarget := cleanRoot + "/."
	if cleanRoot == "/" {
		scanTarget = "/."
	}

	pruneClauses := buildFindPruneClauses(scanTarget, excludes)
	var baseCmd string
	if len(pruneClauses) > 0 {
		baseCmd = fmt.Sprintf(
			"find %s \\( %s \\) -prune -o -type f -print0 | xargs -0 -n 100 stat -c '%%s %%Y %%a %%n'",
			ShellQuote(scanTarget),
			strings.Join(pruneClauses, " -o "),
		)
	} else {
		baseCmd = fmt.Sprintf("find %s -type f -print0 | xargs -0 -n 100 stat -c '%%s %%Y %%a %%n'", ShellQuote(scanTarget))
	}
	cmdStr := baseCmd + `; rc=$?; printf '__DS_SCAN_EOF__:%d\n' "$rc"; exit "$rc"`

	stdout, stderr, err := c.runner.Run(ctx, "-s", serial, "shell", cmdStr)
	stderrText := strings.TrimSpace(string(stderr))
	if err != nil {
		errWithStderr := err
		if stderrText != "" {
			errWithStderr = fmt.Errorf("%w (stderr: %s)", err, stderrText)
		}
		if isFatalADBDisconnectErr(errWithStderr) || len(bytes.TrimSpace(stdout)) == 0 {
			return nil, nil, fmt.Errorf("adb scan %s: %w", cleanRoot, errWithStderr)
		}
	}

	var warnings []string
	for _, wLine := range strings.Split(string(stderr), "\n") {
		if trimmed := strings.TrimSpace(strings.TrimRight(wLine, "\r")); trimmed != "" {
			warnings = append(warnings, trimmed)
		}
	}

	rawLines := strings.Split(string(stdout), "\n")
	lastNonEmpty := -1
	for i := len(rawLines) - 1; i >= 0; i-- {
		if strings.TrimSpace(strings.TrimRight(rawLines[i], "\r")) != "" {
			lastNonEmpty = i
			break
		}
	}
	if lastNonEmpty < 0 {
		if err != nil {
			return nil, nil, fmt.Errorf("adb scan %s: %w (stderr: %s)", cleanRoot, err, stderrText)
		}
		return nil, nil, fmt.Errorf("adb scan %s: truncated scan output (missing completion marker): %w", cleanRoot, io.ErrUnexpectedEOF)
	}

	sentinelLine := strings.TrimSpace(strings.TrimRight(rawLines[lastNonEmpty], "\r"))
	if !strings.HasPrefix(sentinelLine, scanEOFPrefix) {
		return nil, nil, fmt.Errorf("adb scan %s: truncated scan output (missing completion marker): %w", cleanRoot, io.ErrUnexpectedEOF)
	}
	scanRC, rcErr := strconv.Atoi(strings.TrimPrefix(sentinelLine, scanEOFPrefix))
	if rcErr != nil {
		return nil, nil, fmt.Errorf("adb scan %s: malformed completion marker %q: %w", cleanRoot, sentinelLine, io.ErrUnexpectedEOF)
	}
	if scanRC >= 128 {
		return nil, nil, fmt.Errorf("adb scan %s: remote scan terminated by signal (exit %d): %w", cleanRoot, scanRC, io.ErrUnexpectedEOF)
	}

	dataLines := rawLines[:lastNonEmpty]

	prefix := cleanRoot + "/"
	if cleanRoot == "/" {
		prefix = "/"
	}

	var files []RemoteFile
	for _, rawLine := range dataLines {
		if strings.TrimSpace(strings.TrimRight(rawLine, "\r")) == "" {
			continue
		}
		size, mtimeSec, mode, fullPath, parseErr := parseStatLine(rawLine)
		if parseErr != nil {
			warnings = append(warnings, parseErr.Error())
			continue
		}

		cleanedFull := path.Clean(fullPath)
		if !strings.HasPrefix(cleanedFull, prefix) {
			continue
		}
		relPath := strings.TrimPrefix(cleanedFull, prefix)
		validatedRel, valErr := repo.ValidateRelPath(relPath)
		if valErr != nil {
			warnings = append(warnings, fmt.Sprintf("skipped unsafe remote path %q: %v", fullPath, valErr))
			continue
		}
		if matchesAnyExclude(validatedRel, excludes) {
			continue
		}

		files = append(files, RemoteFile{
			RelPath:    validatedRel,
			RemotePath: cleanedFull,
			Size:       size,
			MtimeNs:    mtimeSec * int64(time.Second),
			Mode:       mode,
		})
	}

	if len(files) == 0 && (err != nil || (scanRC != 0 && scanRC != 123)) {
		if err != nil {
			return nil, nil, fmt.Errorf("adb scan %s: %w (stderr: %s)", cleanRoot, err, stderrText)
		}
		return nil, nil, fmt.Errorf("adb scan %s: exited with status %d (stderr: %s)", cleanRoot, scanRC, stderrText)
	}

	if scanRC != 0 && scanRC != 1 && scanRC != 123 {
		warnings = append(warnings, fmt.Sprintf("partial scan warning (remote exit %d)", scanRC))
	} else if (err != nil || scanRC != 0) && len(warnings) == 0 {
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("partial scan warning (%v)", err))
		} else {
			warnings = append(warnings, fmt.Sprintf("partial scan warning (remote exit %d)", scanRC))
		}
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].RelPath < files[j].RelPath
	})
	return files, warnings, nil
}

// ScanRemoteSubtrees scans only the specified relative subtrees beneath remoteRoot
// (e.g. ["Android/data", "Android/obb"]) while normalizing RelPath relative to remoteRoot,
// preserving the __DS_SCAN_EOF__ truncation sentinel, skipping absent subtrees cleanly,
// and tolerating empty benign permission-denied scans (exit 1 / 123) on locked Android 14+ devices.
func (c *Client) ScanRemoteSubtrees(ctx context.Context, serial, remoteRoot string, subtrees, excludes []string) ([]RemoteFile, []string, error) {
	if strings.TrimSpace(remoteRoot) == "" {
		remoteRoot = "/sdcard"
	}
	cleanRoot := path.Clean(remoteRoot)
	prefix := cleanRoot + "/"
	if cleanRoot == "/" {
		prefix = "/"
	}

	var (
		allFiles    []RemoteFile
		allWarnings []string
		seenPaths   = make(map[string]struct{})
	)

	for _, rawSub := range subtrees {
		cleanSub := strings.Trim(strings.TrimSpace(rawSub), "/")
		if cleanSub == "" {
			continue
		}
		validSub, valErr := repo.ValidateRelPath(cleanSub)
		if valErr != nil {
			return nil, nil, fmt.Errorf("adb scoped scan invalid subtree %q: %w", rawSub, valErr)
		}

		subRoot := path.Clean(prefix + validSub)
		scanTarget := subRoot + "/."
		pruneClauses, skipSubtree := buildSubtreeFindPruneClauses(scanTarget, validSub, excludes)
		if skipSubtree {
			continue
		}

		var findCmd string
		if len(pruneClauses) > 0 {
			findCmd = fmt.Sprintf(
				"find %s \\( %s \\) -prune -o -type f -print0 | xargs -0 -n 100 stat -c '%%s %%Y %%a %%n'",
				ShellQuote(scanTarget),
				strings.Join(pruneClauses, " -o "),
			)
		} else {
			findCmd = fmt.Sprintf("find %s -type f -print0 | xargs -0 -n 100 stat -c '%%s %%Y %%a %%n'", ShellQuote(scanTarget))
		}
		cmdStr := fmt.Sprintf(
			"if [ -d %s ]; then %s; rc=$?; printf '__DS_SCAN_EOF__:%%d\\n' \"$rc\"; exit \"$rc\"; else printf '__DS_SCAN_EOF__:0\\n'; fi",
			ShellQuote(subRoot),
			findCmd,
		)

		stdout, stderr, err := c.runner.Run(ctx, "-s", serial, "shell", cmdStr)
		stderrText := strings.TrimSpace(string(stderr))
		if err != nil {
			errWithStderr := err
			if stderrText != "" {
				errWithStderr = fmt.Errorf("%w (stderr: %s)", err, stderrText)
			}
			if isFatalADBDisconnectErr(errWithStderr) || len(bytes.TrimSpace(stdout)) == 0 {
				return nil, nil, fmt.Errorf("adb scoped scan %s: %w", subRoot, errWithStderr)
			}
		}

		var subWarnings []string
		for _, wLine := range strings.Split(string(stderr), "\n") {
			if trimmed := strings.TrimSpace(strings.TrimRight(wLine, "\r")); trimmed != "" {
				subWarnings = append(subWarnings, trimmed)
			}
		}

		rawLines := strings.Split(string(stdout), "\n")
		lastNonEmpty := -1
		for i := len(rawLines) - 1; i >= 0; i-- {
			if strings.TrimSpace(strings.TrimRight(rawLines[i], "\r")) != "" {
				lastNonEmpty = i
				break
			}
		}
		if lastNonEmpty < 0 {
			if err != nil {
				return nil, nil, fmt.Errorf("adb scoped scan %s: %w (stderr: %s)", subRoot, err, stderrText)
			}
			return nil, nil, fmt.Errorf("adb scoped scan %s: truncated scan output (missing completion marker): %w", subRoot, io.ErrUnexpectedEOF)
		}

		sentinelLine := strings.TrimSpace(strings.TrimRight(rawLines[lastNonEmpty], "\r"))
		if !strings.HasPrefix(sentinelLine, scanEOFPrefix) {
			return nil, nil, fmt.Errorf("adb scoped scan %s: truncated scan output (missing completion marker): %w", subRoot, io.ErrUnexpectedEOF)
		}
		scanRC, rcErr := strconv.Atoi(strings.TrimPrefix(sentinelLine, scanEOFPrefix))
		if rcErr != nil {
			return nil, nil, fmt.Errorf("adb scoped scan %s: malformed completion marker %q: %w", subRoot, sentinelLine, io.ErrUnexpectedEOF)
		}
		if scanRC >= 128 {
			return nil, nil, fmt.Errorf("adb scoped scan %s: remote scan terminated by signal (exit %d): %w", subRoot, scanRC, io.ErrUnexpectedEOF)
		}

		subFileCount := 0
		for _, rawLine := range rawLines[:lastNonEmpty] {
			if strings.TrimSpace(strings.TrimRight(rawLine, "\r")) == "" {
				continue
			}
			size, mtimeSec, mode, fullPath, parseErr := parseStatLine(rawLine)
			if parseErr != nil {
				subWarnings = append(subWarnings, parseErr.Error())
				continue
			}

			cleanedFull := path.Clean(fullPath)
			if !strings.HasPrefix(cleanedFull, prefix) {
				continue
			}
			relPath := strings.TrimPrefix(cleanedFull, prefix)
			validatedRel, valErr := repo.ValidateRelPath(relPath)
			if valErr != nil {
				subWarnings = append(subWarnings, fmt.Sprintf("skipped unsafe remote path %q: %v", fullPath, valErr))
				continue
			}
			if matchesAnyExclude(validatedRel, excludes) {
				continue
			}
			if _, dup := seenPaths[validatedRel]; dup {
				continue
			}
			seenPaths[validatedRel] = struct{}{}
			subFileCount++
			allFiles = append(allFiles, RemoteFile{
				RelPath:    validatedRel,
				RemotePath: cleanedFull,
				Size:       size,
				MtimeNs:    mtimeSec * int64(time.Second),
				Mode:       mode,
			})
		}

		benignPartial := scanRC == 0 || scanRC == 1 || scanRC == 123
		if subFileCount == 0 && !benignPartial {
			if err != nil {
				return nil, nil, fmt.Errorf("adb scoped scan %s: %w (stderr: %s)", subRoot, err, stderrText)
			}
			return nil, nil, fmt.Errorf("adb scoped scan %s: exited with status %d (stderr: %s)", subRoot, scanRC, stderrText)
		}
		if !benignPartial {
			subWarnings = append(subWarnings, fmt.Sprintf("partial scoped scan warning on %s (remote exit %d)", validSub, scanRC))
		} else if scanRC != 0 && len(subWarnings) == 0 {
			subWarnings = append(subWarnings, fmt.Sprintf("partial scoped scan warning on %s (remote exit %d)", validSub, scanRC))
		}
		allWarnings = append(allWarnings, subWarnings...)
	}

	sort.Slice(allFiles, func(i, j int) bool {
		return allFiles[i].RelPath < allFiles[j].RelPath
	})
	return allFiles, allWarnings, nil
}

// parseStatLine extracts "%s %Y %a %n" while preserving spaces/special characters in the trailing path.
func parseStatLine(rawLine string) (size int64, mtimeSec int64, mode string, fullPath string, err error) {
	line := strings.TrimRight(rawLine, "\r")
	rest := strings.TrimLeft(line, " \t")

	tok1, after1, ok := cutField(rest)
	if !ok {
		return 0, 0, "", "", fmt.Errorf("malformed stat line %q", line)
	}
	tok2, after2, ok := cutField(strings.TrimLeft(after1, " \t"))
	if !ok {
		return 0, 0, "", "", fmt.Errorf("malformed stat line %q", line)
	}
	tok3, after3, ok := cutField(strings.TrimLeft(after2, " \t"))
	if !ok {
		return 0, 0, "", "", fmt.Errorf("malformed stat line %q", line)
	}
	// Strip the single space delimiter between %a and %n, keeping any leading spaces in filenames intact.
	if len(after3) > 0 && (after3[0] == ' ' || after3[0] == '\t') {
		fullPath = after3[1:]
	} else {
		fullPath = after3
	}
	if fullPath == "" {
		return 0, 0, "", "", fmt.Errorf("empty path in stat line %q", line)
	}

	size, err = strconv.ParseInt(tok1, 10, 64)
	if err != nil {
		return 0, 0, "", "", fmt.Errorf("invalid file size %q: %w", tok1, err)
	}
	mtimeSec, err = strconv.ParseInt(tok2, 10, 64)
	if err != nil {
		return 0, 0, "", "", fmt.Errorf("invalid mtime %q: %w", tok2, err)
	}
	perm, err := strconv.ParseUint(tok3, 8, 32)
	if err != nil {
		return 0, 0, "", "", fmt.Errorf("invalid mode %q: %w", tok3, err)
	}
	mode = fmt.Sprintf("%04o", perm&0o7777)
	return size, mtimeSec, mode, fullPath, nil
}

func cutField(s string) (field string, rest string, ok bool) {
	idx := strings.IndexAny(s, " \t")
	if idx < 0 {
		return "", "", false
	}
	return s[:idx], s[idx:], true
}

func matchesAnyExclude(relPath string, excludes []string) bool {
	if len(excludes) == 0 {
		return false
	}
	base := path.Base(relPath)
	segments := strings.Split(relPath, "/")

	for _, rawPat := range excludes {
		pat := strings.Trim(strings.TrimSpace(rawPat), "/")
		if pat == "" {
			continue
		}
		if matchPattern(pat, relPath) || matchPattern(pat, base) {
			return true
		}
		// Match any individual path segment or cumulative directory prefix (e.g. ".thumbnails", "DCIM/.thumbnails").
		prefix := ""
		for _, seg := range segments {
			if matchPattern(pat, seg) {
				return true
			}
			if prefix == "" {
				prefix = seg
			} else {
				prefix = prefix + "/" + seg
			}
			if matchPattern(pat, prefix) {
				return true
			}
		}
	}
	return false
}

func buildFindPruneClauses(scanTarget string, excludes []string) []string {
	if len(excludes) == 0 {
		return nil
	}
	clauses := make([]string, 0, len(excludes))
	for _, rawPat := range excludes {
		pat := strings.Trim(strings.TrimSpace(rawPat), "/")
		if pat == "" {
			continue
		}
		if strings.Contains(pat, "/") {
			clauses = append(clauses, "-path "+ShellQuote(scanTarget+"/"+pat))
		} else {
			clauses = append(clauses, "-name "+ShellQuote(pat))
		}
	}
	return clauses
}

func buildSubtreeFindPruneClauses(scanTarget, subtree string, excludes []string) ([]string, bool) {
	if len(excludes) == 0 {
		return nil, false
	}
	cleanSub := strings.Trim(strings.TrimSpace(subtree), "/")
	subPrefix := cleanSub + "/"
	clauses := make([]string, 0, len(excludes))
	for _, rawPat := range excludes {
		pat := strings.Trim(strings.TrimSpace(rawPat), "/")
		if pat == "" {
			continue
		}
		if !strings.Contains(pat, "/") {
			clauses = append(clauses, "-name "+ShellQuote(pat))
			continue
		}
		if pat == cleanSub {
			return nil, true
		}
		if strings.HasPrefix(pat, subPrefix) {
			rem := strings.TrimPrefix(pat, subPrefix)
			if rem != "" {
				clauses = append(clauses, "-path "+ShellQuote(scanTarget+"/"+rem))
			}
		}
	}
	return clauses, false
}

func matchPattern(pat, target string) bool {
	if pat == target {
		return true
	}
	matched, err := path.Match(pat, target)
	return err == nil && matched
}

const (
	defaultUSBIdleTimeout      = 60 * time.Second
	defaultWirelessIdleTimeout = 30 * time.Second
	streamHeaderOK             = "__DS_OK__"
	streamHeaderErrPrefix      = "__DS_ERR__:"
	maxStreamErrDrainBytes     = 512
)

type idleTimeoutReader struct {
	rc       io.ReadCloser
	timeout  time.Duration
	cancel   context.CancelFunc
	mu       sync.Mutex
	timedOut bool
}

func (r *idleTimeoutReader) Read(p []byte) (int, error) {
	if r.timeout <= 0 {
		return r.rc.Read(p)
	}
	timer := time.AfterFunc(r.timeout, func() {
		r.mu.Lock()
		r.timedOut = true
		r.mu.Unlock()
		if r.cancel != nil {
			r.cancel()
		}
		_ = r.rc.Close()
	})
	n, err := r.rc.Read(p)
	timer.Stop()
	if err != nil {
		r.mu.Lock()
		timedOut := r.timedOut
		r.mu.Unlock()
		if timedOut {
			return n, fmt.Errorf("adb stream idle timeout after %s: %w", r.timeout, context.DeadlineExceeded)
		}
	}
	return n, err
}

func (r *idleTimeoutReader) Close() error {
	return r.rc.Close()
}

type bufferedReadCloser struct {
	br     *bufio.Reader
	closer io.Closer
}

func (b *bufferedReadCloser) Read(p []byte) (int, error) {
	return b.br.Read(p)
}

func (b *bufferedReadCloser) Close() error {
	return b.closer.Close()
}

// OpenRemoteFile opens a framed binary stream of remotePath via `adb exec-out`
// with default idle timeouts (30s for wireless, 60s for USB).
func (c *Client) OpenRemoteFile(ctx context.Context, serial, remotePath string) (io.ReadCloser, func() ([]byte, error), error) {
	timeout := defaultUSBIdleTimeout
	if IsWirelessSerial(serial) {
		timeout = defaultWirelessIdleTimeout
	}
	return c.OpenRemoteFileWithTimeout(ctx, serial, remotePath, timeout)
}

// OpenRemoteFileWithTimeout opens a framed binary stream of remotePath via `adb exec-out`
// and wraps it with an idle-read watchdog timeout.
func (c *Client) OpenRemoteFileWithTimeout(ctx context.Context, serial, remotePath string, idleTimeout time.Duration) (io.ReadCloser, func() ([]byte, error), error) {
	cmdStr := fmt.Sprintf(
		`sh -c 'if err=$( ( : <"$1" ) 2>&1 ); then printf "__DS_OK__\n"; cat -- "$1" 2>/dev/null; else printf "__DS_ERR__:%%s\n" "$err"; exit 1; fi' _ %s`,
		ShellQuote(remotePath),
	)
	streamCtx, cancelStream := context.WithCancel(ctx)
	rawRC, waitFn, err := c.runner.Stream(streamCtx, "-s", serial, "exec-out", cmdStr)
	if err != nil {
		cancelStream()
		return nil, nil, err
	}

	wrappedWait := func() ([]byte, error) {
		if waitFn == nil {
			cancelStream()
			return nil, nil
		}
		stderrBytes, waitErr := waitFn()
		cancelStream()
		return stderrBytes, waitErr
	}

	idleRC := &idleTimeoutReader{
		rc:      rawRC,
		timeout: idleTimeout,
		cancel:  cancelStream,
	}
	br := bufio.NewReader(idleRC)

	headerLine, readErr := br.ReadString('\n')
	if headerLine == streamHeaderOK+"\n" || headerLine == streamHeaderOK+"\r\n" {
		return &bufferedReadCloser{br: br, closer: idleRC}, wrappedWait, nil
	}

	if strings.HasPrefix(headerLine, streamHeaderErrPrefix) {
		errText := strings.TrimPrefix(headerLine, streamHeaderErrPrefix)
		if rest, _ := io.ReadAll(io.LimitReader(br, maxStreamErrDrainBytes)); len(rest) > 0 {
			errText += string(rest)
		}
		errText = strings.TrimSpace(errText)
		if len(errText) > maxStreamErrDrainBytes {
			errText = errText[:maxStreamErrDrainBytes]
		}
		_ = idleRC.Close()
		stderrBytes, waitErr := wrappedWait()
		if errText == "" {
			errText = strings.TrimSpace(string(stderrBytes))
		}
		if errText == "" && waitErr != nil {
			errText = waitErr.Error()
		}
		if errText == "" {
			errText = "remote open failed"
		}
		return nil, nil, fmt.Errorf("remote open %s: %s", remotePath, errText)
	}

	_ = idleRC.Close()
	stderrBytes, waitErr := wrappedWait()
	stderrMsg := strings.TrimSpace(string(stderrBytes))

	if readErr != nil && !errors.Is(readErr, io.EOF) {
		if stderrMsg != "" {
			return nil, nil, fmt.Errorf("adb stream %s: %s: %w", remotePath, stderrMsg, readErr)
		}
		return nil, nil, fmt.Errorf("adb stream %s: %w", remotePath, readErr)
	}

	detailParts := make([]string, 0, 3)
	if trimmedHeader := strings.TrimSpace(headerLine); trimmedHeader != "" {
		detailParts = append(detailParts, fmt.Sprintf("header=%q", trimmedHeader))
	}
	if stderrMsg != "" {
		detailParts = append(detailParts, stderrMsg)
	}
	if waitErr != nil {
		detailParts = append(detailParts, waitErr.Error())
	}
	if isPerFileRemoteOpenError(headerLine) || isPerFileRemoteOpenError(stderrMsg) {
		if len(detailParts) > 0 {
			return nil, nil, fmt.Errorf("remote open %s: %s", remotePath, strings.Join(detailParts, "; "))
		}
		return nil, nil, fmt.Errorf("remote open %s: permission denied or file unavailable", remotePath)
	}
	if len(detailParts) > 0 {
		return nil, nil, fmt.Errorf("adb stream %s closed before header (%s): %w", remotePath, strings.Join(detailParts, "; "), io.ErrUnexpectedEOF)
	}
	return nil, nil, fmt.Errorf("adb stream %s closed before header: %w", remotePath, io.ErrUnexpectedEOF)
}

func isPerFileRemoteOpenError(msg string) bool {
	lower := strings.ToLower(msg)
	for _, token := range []string{
		"permission denied",
		"no such file",
		"does not exist",
		"operation not permitted",
		"is a directory",
		"can't open",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

type tempFileReadCloser struct {
	file *os.File
	dir  string
}

func (t *tempFileReadCloser) Read(p []byte) (int, error) {
	return t.file.Read(p)
}

func (t *tempFileReadCloser) Close() error {
	closeErr := t.file.Close()
	rmErr := os.RemoveAll(t.dir)
	if closeErr != nil {
		return closeErr
	}
	return rmErr
}

// PullRemoteFileWithTimeout transfers remotePath via `adb pull` (ADB sync protocol)
// into a temporary file while monitoring file growth as an idle watchdog, then returns
// a ReadCloser that cleans up the temporary directory upon Close.
func (c *Client) PullRemoteFileWithTimeout(ctx context.Context, serial, remotePath string, idleTimeout time.Duration) (io.ReadCloser, func() ([]byte, error), error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return nil, nil, errors.New("invalid device serial")
	}
	if idleTimeout <= 0 {
		idleTimeout = defaultWirelessIdleTimeout
	}

	tmpDir, err := os.MkdirTemp("", "droidshadow-pull-*")
	if err != nil {
		return nil, nil, fmt.Errorf("create temp pull dir: %w", err)
	}
	localPath := filepath.Join(tmpDir, "payload.bin")

	pullCtx, cancelPull := context.WithCancel(ctx)
	doneCh := make(chan struct{})

	var (
		timedOutMu sync.Mutex
		timedOut   bool
	)
	pollInterval := idleTimeout / 3
	if pollInterval > time.Second {
		pollInterval = time.Second
	}
	if pollInterval < 20*time.Millisecond {
		pollInterval = 20 * time.Millisecond
	}

	go func() {
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()
		lastProgress := time.Now()
		var lastSize int64 = -1
		for {
			select {
			case <-doneCh:
				return
			case <-pullCtx.Done():
				return
			case <-ticker.C:
				if info, statErr := os.Stat(localPath); statErr == nil {
					if info.Size() > lastSize {
						lastSize = info.Size()
						lastProgress = time.Now()
					}
				}
				if time.Since(lastProgress) > idleTimeout {
					timedOutMu.Lock()
					timedOut = true
					timedOutMu.Unlock()
					cancelPull()
					return
				}
			}
		}
	}()

	stdout, stderr, runErr := c.runner.Run(pullCtx, "-s", cleanSerial, "pull", remotePath, localPath)
	close(doneCh)
	cancelPull()

	timedOutMu.Lock()
	wasTimedOut := timedOut
	timedOutMu.Unlock()

	if wasTimedOut && ctx.Err() == nil {
		_ = os.RemoveAll(tmpDir)
		return nil, nil, fmt.Errorf("adb pull %s idle timeout after %s: %w", remotePath, idleTimeout, context.DeadlineExceeded)
	}
	if runErr != nil {
		_ = os.RemoveAll(tmpDir)
		combined := strings.TrimSpace(strings.TrimSpace(string(stderr)) + " " + strings.TrimSpace(string(stdout)))
		if isPerFileRemoteOpenError(combined) {
			return nil, nil, fmt.Errorf("remote open %s: %s", remotePath, combined)
		}
		if combined != "" {
			return nil, nil, fmt.Errorf("adb pull %s: %w (%s)", remotePath, runErr, combined)
		}
		return nil, nil, fmt.Errorf("adb pull %s: %w", remotePath, runErr)
	}

	f, openErr := os.Open(localPath)
	if openErr != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, nil, fmt.Errorf("open pulled file %s: %w", remotePath, openErr)
	}
	waitFn := func() ([]byte, error) {
		return nil, nil
	}
	return &tempFileReadCloser{file: f, dir: tmpDir}, waitFn, nil
}

// ReversePort maps devicePort on the Android device to hostPort on the PC over USB ADB.
func (c *Client) ReversePort(ctx context.Context, serial string, devicePort, hostPort int) error {
	_, stderr, err := c.runner.Run(ctx, "-s", serial, "reverse", fmt.Sprintf("tcp:%d", devicePort), fmt.Sprintf("tcp:%d", hostPort))
	if err != nil {
		return fmt.Errorf("adb reverse: %w (stderr: %s)", err, strings.TrimSpace(string(stderr)))
	}
	return nil
}

// ForwardPort maps hostPort on the PC to devicePort on the Android device over USB ADB.
func (c *Client) ForwardPort(ctx context.Context, serial string, hostPort, devicePort int) error {
	_, stderr, err := c.runner.Run(ctx, "-s", serial, "forward", fmt.Sprintf("tcp:%d", hostPort), fmt.Sprintf("tcp:%d", devicePort))
	if err != nil {
		return fmt.Errorf("adb forward: %w (stderr: %s)", err, strings.TrimSpace(string(stderr)))
	}
	return nil
}

// MDNSService represents a Wireless Debugging endpoint advertised via `adb mdns services`.
type MDNSService struct {
	Name        string `json:"name"`
	ServiceType string `json:"service_type"`
	Address     string `json:"address"`
	Role        string `json:"role"` // "pair", "connect", or "other"
}

func validateHostPort(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("address is required")
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", errors.New("invalid address: must not start with '-'")
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return "", errors.New("invalid address: must not contain whitespace")
	}
	host, portStr, err := net.SplitHostPort(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid address (expected host:port): %w", err)
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.HasPrefix(host, "-") {
		return "", errors.New("invalid address host")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid port %q (must be 1..65535)", portStr)
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func validatePairingCode(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("pairing code is required")
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", errors.New("invalid pairing code: must not start with '-'")
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return "", errors.New("invalid pairing code: must not contain whitespace")
	}
	return trimmed, nil
}

func combineADBOutput(stdout, stderr []byte) string {
	out := strings.TrimSpace(string(stdout))
	errOut := strings.TrimSpace(string(stderr))
	switch {
	case out != "" && errOut != "":
		return out + "\n" + errOut
	case out != "":
		return out
	default:
		return errOut
	}
}

// Pair executes `adb pair <addr> <code>` for Android 11+ Wireless Debugging.
func (c *Client) Pair(ctx context.Context, addr, code string) (string, error) {
	cleanAddr, err := validateHostPort(addr)
	if err != nil {
		return "", err
	}
	cleanCode, err := validatePairingCode(code)
	if err != nil {
		return "", err
	}

	stdout, stderr, runErr := c.runner.Run(ctx, "pair", cleanAddr, cleanCode)
	combined := combineADBOutput(stdout, stderr)
	lower := strings.ToLower(combined)

	if runErr != nil {
		if combined != "" {
			return combined, fmt.Errorf("adb pair %s: %s (%w)", cleanAddr, combined, runErr)
		}
		return "", fmt.Errorf("adb pair %s: %w", cleanAddr, runErr)
	}
	if (strings.Contains(lower, "failed") || strings.Contains(lower, "error:")) && !strings.Contains(lower, "successfully paired") {
		return combined, fmt.Errorf("adb pair %s: %s", cleanAddr, combined)
	}
	return combined, nil
}

// Connect executes `adb connect <addr>` to attach a Wireless Debugging target.
func (c *Client) Connect(ctx context.Context, addr string) (string, error) {
	cleanAddr, err := validateHostPort(addr)
	if err != nil {
		return "", err
	}

	stdout, stderr, runErr := c.runner.Run(ctx, "connect", cleanAddr)
	combined := combineADBOutput(stdout, stderr)
	lower := strings.ToLower(combined)

	if runErr != nil {
		if combined != "" {
			return combined, fmt.Errorf("adb connect %s: %s (%w)", cleanAddr, combined, runErr)
		}
		return "", fmt.Errorf("adb connect %s: %w", cleanAddr, runErr)
	}
	if !strings.Contains(lower, "connected to") ||
		strings.Contains(lower, "failed") ||
		strings.Contains(lower, "unable") ||
		strings.Contains(lower, "cannot") {
		msg := combined
		if msg == "" {
			msg = "unexpected empty response from adb connect"
		}
		return combined, fmt.Errorf("adb connect %s: %s", cleanAddr, msg)
	}
	return combined, nil
}

// Disconnect executes `adb disconnect <addr>` to detach a Wireless Debugging target.
func (c *Client) Disconnect(ctx context.Context, addr string) (string, error) {
	cleanAddr, err := validateHostPort(addr)
	if err != nil {
		return "", err
	}

	stdout, stderr, runErr := c.runner.Run(ctx, "disconnect", cleanAddr)
	combined := combineADBOutput(stdout, stderr)
	if runErr != nil {
		if combined != "" {
			return combined, fmt.Errorf("adb disconnect %s: %s (%w)", cleanAddr, combined, runErr)
		}
		return "", fmt.Errorf("adb disconnect %s: %w", cleanAddr, runErr)
	}
	return combined, nil
}

// DiscoverMDNS runs `adb mdns services` and parses advertised LAN Wireless Debugging endpoints.
func (c *Client) DiscoverMDNS(ctx context.Context) ([]MDNSService, error) {
	stdout, stderr, err := c.runner.Run(ctx, "mdns", "services")
	if err != nil {
		return nil, fmt.Errorf("adb mdns services: %w (stderr: %s)", err, strings.TrimSpace(string(stderr)))
	}

	services := make([]MDNSService, 0)
	for _, rawLine := range strings.Split(string(stdout), "\n") {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if line == "" || strings.HasPrefix(line, "*") || strings.HasPrefix(strings.ToLower(line), "list of discovered mdns services") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		serviceType := fields[len(fields)-2]
		addr := fields[len(fields)-1]
		name := strings.Join(fields[:len(fields)-2], " ")

		lowerType := strings.ToLower(serviceType)
		role := "other"
		switch {
		case strings.Contains(lowerType, "pairing"):
			role = "pair"
		case strings.Contains(lowerType, "connect"):
			role = "connect"
		}

		services = append(services, MDNSService{
			Name:        name,
			ServiceType: serviceType,
			Address:     addr,
			Role:        role,
		})
	}
	return services, nil
}

// OwnedServerKiller is an optional interface implemented by runners that track
// whether they launched the local adb daemon and can clean it up on exit.
type OwnedServerKiller interface {
	KillOwnedServer(ctx context.Context) (bool, error)
}

// KillOwnedServer stops the local adb daemon if this client's runner launched it
// (i.e. no adb server was listening prior to this client's first server command).
func (c *Client) KillOwnedServer(ctx context.Context) (bool, error) {
	if c == nil || c.runner == nil {
		return false, nil
	}
	killer, ok := c.runner.(OwnedServerKiller)
	if !ok {
		return false, nil
	}
	return killer.KillOwnedServer(ctx)
}

// RestartServer restarts the local adb daemon (`adb kill-server` followed by `adb start-server`).
func (c *Client) RestartServer(ctx context.Context) error {
	_, _, _ = c.runner.Run(ctx, "kill-server")
	_, stderr, err := c.runner.Run(ctx, "start-server")
	if err != nil {
		return fmt.Errorf("adb start-server: %w (stderr: %s)", err, strings.TrimSpace(string(stderr)))
	}
	return nil
}

// InstallAPK installs a local .apk file onto the target Android device (`adb -s <serial> install -r <apkPath>`).
func (c *Client) InstallAPK(ctx context.Context, serial, apkPath string) (string, error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return "", errors.New("invalid device serial")
	}
	cleanAPK := strings.TrimSpace(apkPath)
	if cleanAPK == "" || strings.HasPrefix(cleanAPK, "-") {
		return "", errors.New("invalid APK path")
	}
	info, err := os.Stat(cleanAPK)
	if err != nil {
		return "", fmt.Errorf("stat APK %q: %w", cleanAPK, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("APK path %q is a directory", cleanAPK)
	}

	stdout, stderr, runErr := c.runner.Run(ctx, "-s", cleanSerial, "install", "-r", "--user", "0", cleanAPK)
	combined := combineADBOutput(stdout, stderr)
	lower := strings.ToLower(combined)
	if runErr != nil && (strings.Contains(lower, "unknown option") || strings.Contains(lower, "unrecognized option")) {
		stdout, stderr, runErr = c.runner.Run(ctx, "-s", cleanSerial, "install", "-r", cleanAPK)
		combined = combineADBOutput(stdout, stderr)
		lower = strings.ToLower(combined)
	}
	if runErr != nil {
		if combined != "" {
			return combined, fmt.Errorf("adb install: %s (%w)", combined, runErr)
		}
		return "", fmt.Errorf("adb install: %w", runErr)
	}
	if (strings.Contains(lower, "failure") || strings.Contains(lower, "failed")) && !strings.Contains(lower, "success") {
		return combined, fmt.Errorf("adb install: %s", combined)
	}
	return combined, nil
}

// IsPackageInstalled reports whether pkg is installed on the target Android device.
func (c *Client) IsPackageInstalled(ctx context.Context, serial, pkg string) (bool, error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return false, errors.New("invalid device serial")
	}
	cleanPkg := strings.TrimSpace(pkg)
	if cleanPkg == "" || strings.HasPrefix(cleanPkg, "-") {
		return false, errors.New("invalid package name")
	}
	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", "pm path "+ShellQuote(cleanPkg))
	out := strings.TrimSpace(string(stdout))
	if strings.Contains(out, "package:") {
		return true, nil
	}
	if err != nil {
		// pm path exits non-zero when the package is absent.
		if out == "" && strings.TrimSpace(string(stderr)) == "" {
			return false, nil
		}
		return false, nil
	}
	return false, nil
}

// DeviceIdentity holds the PC-verified hardware serial and friendly display model for a device.
type DeviceIdentity struct {
	HardwareDeviceID string `json:"hardware_device_id"`
	DeviceModel      string `json:"device_model"`
}

// ResolveHardwareSerial extracts the stable hardware serial for an ADB device.
// It prefers ro.serialno / ro.boot.serialno from DeviceInfo, falls back to the
// mDNS transport serial prefix or a non-wireless USB serial, and returns "" if
// only an ephemeral wireless host:port endpoint is available.
func ResolveHardwareSerial(transportSerial string, info DeviceInfo) string {
	candidates := []string{
		strings.TrimSpace(info.HardwareSerial),
		extractMDNSSerial(transportSerial),
	}
	cleanTransport := strings.TrimSpace(transportSerial)
	if cleanTransport != "" && !IsWirelessSerial(cleanTransport) {
		candidates = append(candidates, cleanTransport)
	}
	for _, cand := range candidates {
		if validated, err := validateHardwareDeviceID(cand); err == nil && validated != "" {
			return validated
		}
	}
	return ""
}

// ResolveDisplayModel selects the preferred user-facing model label from DeviceInfo or fallbackModel.
func ResolveDisplayModel(info DeviceInfo, fallbackModel string) string {
	candidates := []string{
		info.MarketName,
		info.Model,
		fallbackModel,
	}
	for _, cand := range candidates {
		if validated, err := validateHardwareDeviceModel(cand); err == nil && validated != "" {
			return validated
		}
	}
	return ""
}

// ResolveDeviceIdentity queries GetDeviceInfo for serial and extracts its stable hardware serial
// and friendly display model. If GetDeviceInfo fails, it still falls back to a non-wireless USB
// or mDNS serial and fallbackModel when available.
func (c *Client) ResolveDeviceIdentity(ctx context.Context, serial, fallbackModel string) DeviceIdentity {
	infoCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	info, err := c.GetDeviceInfo(infoCtx, serial)
	cancel()
	if err != nil {
		return DeviceIdentity{
			HardwareDeviceID: ResolveHardwareSerial(serial, DeviceInfo{Serial: serial}),
			DeviceModel:      ResolveDisplayModel(DeviceInfo{}, fallbackModel),
		}
	}
	return DeviceIdentity{
		HardwareDeviceID: ResolveHardwareSerial(serial, info),
		DeviceModel:      ResolveDisplayModel(info, fallbackModel),
	}
}

func validateHardwareDeviceID(raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return "", nil
	}
	if len(clean) > 128 || strings.HasPrefix(clean, "-") || !isSafeIdentifier(clean) {
		return "", fmt.Errorf("invalid hardware_device_id %q", raw)
	}
	return clean, nil
}

func validateHardwareDeviceModel(raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return "", nil
	}
	if strings.HasPrefix(clean, "-") {
		return "", fmt.Errorf("invalid hardware_device_model %q", raw)
	}
	for _, r := range clean {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("invalid hardware_device_model %q", raw)
		}
	}
	runes := []rune(clean)
	if len(runes) > 128 {
		clean = strings.TrimSpace(string(runes[:128]))
	}
	return clean, nil
}

func appendCompanionIdentityExtras(cmd string, identity DeviceIdentity) (string, error) {
	hwID, err := validateHardwareDeviceID(identity.HardwareDeviceID)
	if err != nil {
		return "", err
	}
	hwModel, err := validateHardwareDeviceModel(identity.DeviceModel)
	if err != nil {
		return "", err
	}
	if hwID != "" {
		cmd += " --es hardware_device_id " + ShellQuote(hwID)
	}
	if hwModel != "" {
		cmd += " --es hardware_device_model " + ShellQuote(hwModel)
	}
	return cmd, nil
}

// TriggerCompanionSync launches the DroidShadow Companion activity with ACTION_SYNC_NOW
// so it automatically syncs Contacts, SMS, Call Logs, and Calendar over adb reverse or LAN mTLS.
// When port is outside 1..65535, `--ei server_port` is omitted so Companion falls back to its
// configured server URL. Over wireless ADB, `--ez prefer_lan true` hints paired apps to prefer
// direct LAN mTLS over the fragile wireless `adb reverse` tunnel.
func (c *Client) TriggerCompanionSync(ctx context.Context, serial string, port int, token string, identity DeviceIdentity) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}

	cmd := "am start -n com.droidshadow.companion/.MainActivity -a com.droidshadow.companion.ACTION_SYNC_NOW --ez auto_sync true --ez structured_only true"
	if port > 0 && port <= 65535 {
		cmd += fmt.Sprintf(" --ei server_port %d", port)
	}
	if IsWirelessSerial(cleanSerial) {
		cmd += " --ez prefer_lan true"
	}
	if token != "" {
		cmd += " --es token " + ShellQuote(token)
	}
	var err error
	cmd, err = appendCompanionIdentityExtras(cmd, identity)
	if err != nil {
		return err
	}

	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", cmd)
	combined := combineADBOutput(stdout, stderr)
	if err != nil {
		if combined != "" {
			return fmt.Errorf("adb am start: %s (%w)", combined, err)
		}
		return fmt.Errorf("adb am start: %w", err)
	}
	if strings.Contains(strings.ToLower(combined), "error:") {
		return fmt.Errorf("adb am start: %s", combined)
	}
	return nil
}

// TriggerCompanionHybridSync launches the DroidShadow Companion activity with
// ACTION_HYBRID_SYNC so it can acknowledge and stream non-sandbox /sdcard files +
// personal data directly over authenticated LAN mTLS into a PC-managed hybrid session.
// Intentionally omits `--ez auto_sync true`, server URLs, ports, and Bearer tokens:
// legacy APKs safely ignore this action, and up-to-date APKs use their locally pinned
// MTLSStore / ca_fp-verified mDNS endpoint exclusively.
func (c *Client) TriggerCompanionHybridSync(ctx context.Context, serial, hybridSessionID string, identity DeviceIdentity) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}
	cleanSessionID := strings.TrimSpace(hybridSessionID)
	if !isSafeIdentifier(cleanSessionID) {
		return fmt.Errorf("invalid hybrid_session_id %q", hybridSessionID)
	}

	cmd := "am start -n com.droidshadow.companion/.MainActivity -a com.droidshadow.companion.ACTION_HYBRID_SYNC --es hybrid_session_id " + ShellQuote(cleanSessionID)
	var err error
	cmd, err = appendCompanionIdentityExtras(cmd, identity)
	if err != nil {
		return err
	}

	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", cmd)
	combined := combineADBOutput(stdout, stderr)
	if err != nil {
		if combined != "" {
			return fmt.Errorf("adb am start hybrid: %s (%w)", combined, err)
		}
		return fmt.Errorf("adb am start hybrid: %w", err)
	}
	if strings.Contains(strings.ToLower(combined), "error:") {
		return fmt.Errorf("adb am start hybrid: %s", combined)
	}
	return nil
}

// TriggerCompanionRestore launches the DroidShadow Companion activity with
// ACTION_RESTORE_PERSONAL so the user can restore personal datasets back to Android.
// When port is outside 1..65535, `--ei server_port` is omitted; over wireless ADB,
// `--ez prefer_lan true` hints paired apps to prefer direct LAN mTLS.
func (c *Client) TriggerCompanionRestore(
	ctx context.Context,
	serial string,
	port int,
	token string,
	snapshotID string,
	kinds []string,
	filterID string,
	selectedCount int,
	identity DeviceIdentity,
) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}
	cleanSnap := strings.TrimSpace(snapshotID)
	if !isSafeIdentifier(cleanSnap) {
		return fmt.Errorf("invalid snapshot_id %q", snapshotID)
	}
	cleanFilter := strings.TrimSpace(filterID)
	if cleanFilter != "" && !isSafeIdentifier(cleanFilter) {
		return fmt.Errorf("invalid filter_id %q", filterID)
	}

	validKinds := make([]string, 0, len(kinds))
	seen := make(map[string]bool, len(kinds))
	for _, raw := range kinds {
		k := strings.TrimSpace(raw)
		switch k {
		case "contacts", "sms", "call_logs", "calendar":
			if !seen[k] {
				seen[k] = true
				validKinds = append(validKinds, k)
			}
		default:
			return fmt.Errorf("unsupported personal dataset kind %q", raw)
		}
	}

	cmd := fmt.Sprintf(
		"am start -n com.droidshadow.companion/.MainActivity -a com.droidshadow.companion.ACTION_RESTORE_PERSONAL --es snapshot_id %s",
		ShellQuote(cleanSnap),
	)
	if port > 0 && port <= 65535 {
		cmd += fmt.Sprintf(" --ei server_port %d", port)
	}
	if IsWirelessSerial(cleanSerial) {
		cmd += " --ez prefer_lan true"
	}
	if len(validKinds) > 0 {
		cmd += " --es kinds " + ShellQuote(strings.Join(validKinds, ","))
	}
	if cleanFilter != "" {
		cmd += " --es filter_id " + ShellQuote(cleanFilter)
		if selectedCount > 0 {
			cmd += fmt.Sprintf(" --ei selected_count %d", selectedCount)
		}
	}
	if token != "" {
		cmd += " --es token " + ShellQuote(token)
	}
	var err error
	cmd, err = appendCompanionIdentityExtras(cmd, identity)
	if err != nil {
		return err
	}

	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", cmd)
	combined := combineADBOutput(stdout, stderr)
	if err != nil {
		if combined != "" {
			return fmt.Errorf("adb am start: %s (%w)", combined, err)
		}
		return fmt.Errorf("adb am start: %w", err)
	}
	if strings.Contains(strings.ToLower(combined), "error:") {
		return fmt.Errorf("adb am start: %s", combined)
	}
	return nil
}

const companionExcludesRemotePath = "/sdcard/Android/data/com.droidshadow.companion/files/excludes.json"

// CompanionExcludesConfig represents the unified exclude rules persisted on the Companion app.
type CompanionExcludesConfig struct {
	Excludes  []string `json:"excludes"`
	UpdatedAt int64    `json:"updated_at"`
}

// ReadCompanionExcludes reads excludes.json from the Companion app's external files directory.
// Returns (cfg, false, nil) if the file does not exist yet on the device.
func (c *Client) ReadCompanionExcludes(ctx context.Context, serial string) (CompanionExcludesConfig, bool, error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return CompanionExcludesConfig{}, false, errors.New("invalid device serial")
	}
	cmd := fmt.Sprintf("cat -- %s", ShellQuote(companionExcludesRemotePath))
	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", cmd)
	combined := combineADBOutput(stdout, stderr)
	if err != nil {
		lower := strings.ToLower(combined)
		if strings.Contains(lower, "no such file") || strings.Contains(lower, "permission denied") {
			return CompanionExcludesConfig{}, false, nil
		}
		return CompanionExcludesConfig{}, false, fmt.Errorf("adb read companion excludes: %s (%w)", combined, err)
	}
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return CompanionExcludesConfig{}, false, nil
	}
	var cfg CompanionExcludesConfig
	if err := json.Unmarshal(trimmed, &cfg); err != nil {
		return CompanionExcludesConfig{}, false, fmt.Errorf("decode companion excludes: %w", err)
	}
	return cfg, true, nil
}

// PushCompanionExcludes broadcasts unified exclude rules to ExcludesSyncReceiver on the device.
func (c *Client) PushCompanionExcludes(ctx context.Context, serial string, cfg CompanionExcludesConfig) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}
	rawExcludes, err := json.Marshal(cfg.Excludes)
	if err != nil {
		return err
	}
	cmd := fmt.Sprintf(
		"am broadcast -n com.droidshadow.companion/.ExcludesSyncReceiver -a com.droidshadow.companion.ACTION_SYNC_EXCLUDES --es excludes_json %s --el updated_at %d",
		ShellQuote(string(rawExcludes)),
		cfg.UpdatedAt,
	)
	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", cmd)
	combined := combineADBOutput(stdout, stderr)
	if err != nil {
		if combined != "" {
			return fmt.Errorf("adb push companion excludes: %s (%w)", combined, err)
		}
		return fmt.Errorf("adb push companion excludes: %w", err)
	}
	return nil
}

const companionPrefsRemotePath = "/sdcard/Android/data/com.droidshadow.companion/files/adb_prefs.json"

// CompanionPrefsConfig represents unified ADB backup preferences persisted on both server and Companion app.
type CompanionPrefsConfig struct {
	CaptureHomescreen bool  `json:"capture_homescreen"`
	UpdatedAt         int64 `json:"updated_at"`
}

// ReadCompanionPrefs reads adb_prefs.json from the Companion app's external files directory.
// Returns (cfg, false, nil) if the file does not exist yet on the device.
func (c *Client) ReadCompanionPrefs(ctx context.Context, serial string) (CompanionPrefsConfig, bool, error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return CompanionPrefsConfig{}, false, errors.New("invalid device serial")
	}
	cmd := fmt.Sprintf("cat -- %s", ShellQuote(companionPrefsRemotePath))
	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", cmd)
	combined := combineADBOutput(stdout, stderr)
	if err != nil {
		lower := strings.ToLower(combined)
		if strings.Contains(lower, "no such file") || strings.Contains(lower, "permission denied") {
			return CompanionPrefsConfig{}, false, nil
		}
		return CompanionPrefsConfig{}, false, fmt.Errorf("adb read companion prefs: %s (%w)", combined, err)
	}
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return CompanionPrefsConfig{}, false, nil
	}
	var cfg CompanionPrefsConfig
	if err := json.Unmarshal(trimmed, &cfg); err != nil {
		return CompanionPrefsConfig{}, false, fmt.Errorf("decode companion prefs: %w", err)
	}
	return cfg, true, nil
}

// PushCompanionPrefs broadcasts unified ADB backup preferences to AdbPrefsSyncReceiver on the device.
func (c *Client) PushCompanionPrefs(ctx context.Context, serial string, cfg CompanionPrefsConfig) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}
	cmd := fmt.Sprintf(
		"am broadcast -n com.droidshadow.companion/.AdbPrefsSyncReceiver -a com.droidshadow.companion.ACTION_SYNC_ADB_PREFS --ez capture_homescreen %t --el updated_at %d",
		cfg.CaptureHomescreen,
		cfg.UpdatedAt,
	)
	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", cmd)
	combined := combineADBOutput(stdout, stderr)
	if err != nil {
		if combined != "" {
			return fmt.Errorf("adb push companion prefs: %s (%w)", combined, err)
		}
		return fmt.Errorf("adb push companion prefs: %w", err)
	}
	return nil
}

func isSafeIdentifier(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-') {
			return false
		}
	}
	return true
}

func validateRemoteAbsPath(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" || strings.ContainsRune(trimmed, '\x00') || strings.HasPrefix(trimmed, "-") {
		return "", fmt.Errorf("invalid remote path %q", p)
	}
	if !strings.HasPrefix(trimmed, "/") {
		return "", fmt.Errorf("remote path must be absolute: %q", p)
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("unsafe remote path traversal %q", p)
		}
	}
	cleaned := path.Clean(trimmed)
	if !strings.HasPrefix(cleaned, "/") || cleaned == "/" {
		return "", fmt.Errorf("unsafe remote path %q", p)
	}
	return cleaned, nil
}

// EnsureRemoteDir creates remoteDir (and any missing parents) on the device via mkdir -p.
func (c *Client) EnsureRemoteDir(ctx context.Context, serial, remoteDir string) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}
	cleanDir, err := validateRemoteAbsPath(remoteDir)
	if err != nil {
		return err
	}
	stdout, stderr, runErr := c.runner.Run(ctx, "-s", cleanSerial, "shell", "mkdir -p "+ShellQuote(cleanDir))
	if runErr != nil {
		combined := combineADBOutput(stdout, stderr)
		if combined != "" {
			return fmt.Errorf("adb mkdir -p %s: %s (%w)", cleanDir, combined, runErr)
		}
		return fmt.Errorf("adb mkdir -p %s: %w", cleanDir, runErr)
	}
	return nil
}

// PushFile pushes localPath onto remotePath using `adb -s <serial> push`.
func (c *Client) PushFile(ctx context.Context, serial, localPath, remotePath string) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}
	cleanLocal := strings.TrimSpace(localPath)
	if cleanLocal == "" || strings.HasPrefix(cleanLocal, "-") {
		return errors.New("invalid local path")
	}
	cleanRemote, err := validateRemoteAbsPath(remotePath)
	if err != nil {
		return err
	}

	stdout, stderr, runErr := c.runner.Run(ctx, "-s", cleanSerial, "push", cleanLocal, cleanRemote)
	combined := combineADBOutput(stdout, stderr)
	if runErr != nil {
		if combined != "" {
			return fmt.Errorf("adb push: %s (%w)", combined, runErr)
		}
		return fmt.Errorf("adb push: %w", runErr)
	}
	lower := strings.ToLower(combined)
	if strings.Contains(lower, "error:") || strings.Contains(lower, "failed to copy") {
		return fmt.Errorf("adb push: %s", combined)
	}
	return nil
}

// SetRemoteMtime updates the modification timestamp of remotePath on the device using UTC POSIX touch.
func (c *Client) SetRemoteMtime(ctx context.Context, serial, remotePath string, mtime time.Time) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}
	cleanRemote, err := validateRemoteAbsPath(remotePath)
	if err != nil {
		return err
	}
	if mtime.IsZero() || mtime.Unix() <= 0 {
		return nil
	}
	stamp := mtime.UTC().Format("200601021504.05")
	cmd := fmt.Sprintf("TZ=UTC0 touch -m -t %s %s", stamp, ShellQuote(cleanRemote))
	stdout, stderr, runErr := c.runner.Run(ctx, "-s", cleanSerial, "shell", cmd)
	if runErr != nil {
		combined := combineADBOutput(stdout, stderr)
		if combined != "" {
			return fmt.Errorf("adb touch %s: %s (%w)", cleanRemote, combined, runErr)
		}
		return fmt.Errorf("adb touch %s: %w", cleanRemote, runErr)
	}
	return nil
}

// HashRemoteFile streams remotePath over `adb exec-out` and returns its lowercase BLAKE3 hex digest.
func (c *Client) HashRemoteFile(ctx context.Context, serial, remotePath string) (string, error) {
	rc, waitFn, err := c.OpenRemoteFile(ctx, serial, remotePath)
	if err != nil {
		return "", err
	}
	hasher := blake3.New(32, nil)
	_, copyErr := io.Copy(hasher, rc)
	closeErr := rc.Close()
	stderrBytes, waitErr := waitFn()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if waitErr != nil {
		if msg := strings.TrimSpace(string(stderrBytes)); msg != "" {
			return "", fmt.Errorf("%s (%w)", msg, waitErr)
		}
		return "", waitErr
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

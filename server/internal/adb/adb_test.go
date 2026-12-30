package adb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"droidshadow/server/internal/chunker"
	"droidshadow/server/internal/crypto"
	"droidshadow/server/internal/repo"
)

type virtualFile struct {
	data         []byte
	reportedSize int64
	mtimeSec     int64
	mode         string
	openErr      string
	catErr       error
}

type mockRunner struct {
	mu            sync.Mutex
	devicesOut    string
	propsOut      string
	propsHook     func(call int) ([]byte, []byte, error)
	propsCalls    int
	probeHook     func(call int, serial string) error
	probeCalls    int
	pmModernOut   string
	pmModernErr   error
	pmLegacyOut   string
	pmLegacyErr   error
	pmSystemOut   string
	scanWarnings  string
	scanErr       error
	scanTruncate  bool
	scanExitCode  int
	lastScanCmd   string
	files         map[string]*virtualFile
	streamCount   int
	streamHook    func(ctx context.Context, serial, remotePath string, call int) (io.ReadCloser, func() ([]byte, error), error, bool)
	pairOut       string
	pairErr       error
	connectOut      string
	connectErr      error
	connectCalls    []string
	connectHook     func(addr string) (string, error)
	disconnectOut   string
	disconnectCalls []string
	mdnsOut         string
	installOut    string
}

func (m *mockRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(args) >= 2 && args[0] == "devices" {
		return []byte(m.devicesOut), nil, nil
	}
	if len(args) >= 3 && args[0] == "pair" {
		return []byte(m.pairOut), nil, m.pairErr
	}
	if len(args) >= 2 && args[0] == "connect" {
		m.connectCalls = append(m.connectCalls, args[1])
		if m.connectHook != nil {
			out, err := m.connectHook(args[1])
			return []byte(out), nil, err
		}
		return []byte(m.connectOut), nil, m.connectErr
	}
	if len(args) >= 2 && args[0] == "disconnect" {
		m.disconnectCalls = append(m.disconnectCalls, args[1])
		return []byte(m.disconnectOut), nil, nil
	}
	if len(args) >= 2 && args[0] == "mdns" && args[1] == "services" {
		return []byte(m.mdnsOut), nil, nil
	}
	if len(args) >= 5 && args[0] == "-s" && args[2] == "install" {
		return []byte(m.installOut), nil, nil
	}

	// Strip optional "-s <serial>" prefix.
	serial := ""
	rest := args
	if len(rest) >= 2 && rest[0] == "-s" {
		serial = rest[1]
		rest = rest[2:]
	}
	if len(rest) >= 3 && rest[0] == "push" {
		data, err := os.ReadFile(rest[1])
		if err != nil {
			return nil, []byte(err.Error()), err
		}
		if m.files == nil {
			m.files = make(map[string]*virtualFile)
		}
		m.files[rest[2]] = &virtualFile{data: data, mtimeSec: 1700003000, mode: "660"}
		return []byte("1 file pushed"), nil, nil
	}
	if len(rest) >= 3 && rest[0] == "pull" {
		remotePath := rest[1]
		localPath := rest[2]
		m.streamCount++
		callNum := m.streamCount
		hook := m.streamHook
		vf, ok := m.files[remotePath]
		if hook != nil {
			m.mu.Unlock()
			rc, waitFn, err, handled := hook(ctx, serial, remotePath, callNum)
			m.mu.Lock()
			if handled {
				if err != nil {
					return nil, []byte(err.Error()), err
				}
				raw, readErr := io.ReadAll(rc)
				_ = rc.Close()
				var stderrBytes []byte
				var waitErr error
				if waitFn != nil {
					stderrBytes, waitErr = waitFn()
				}
				if readErr != nil {
					return nil, stderrBytes, readErr
				}
				if waitErr != nil {
					return nil, stderrBytes, waitErr
				}
				payload := bytes.TrimPrefix(raw, []byte("__DS_OK__\n"))
				if writeErr := os.WriteFile(localPath, payload, 0o600); writeErr != nil {
					return nil, nil, writeErr
				}
				return []byte("1 file pulled"), nil, nil
			}
		}
		if !ok {
			return nil, []byte(fmt.Sprintf("adb: error: remote object '%s' does not exist", remotePath)), errors.New("exit status 1")
		}
		if vf.openErr != "" {
			return nil, []byte(vf.openErr), errors.New("exit status 1")
		}
		if vf.catErr != nil {
			return nil, []byte(vf.catErr.Error()), vf.catErr
		}
		if writeErr := os.WriteFile(localPath, vf.data, 0o600); writeErr != nil {
			return nil, nil, writeErr
		}
		return []byte("1 file pulled"), nil, nil
	}
	if len(rest) >= 2 && rest[0] == "shell" {
		cmdStr := strings.Join(rest[1:], " ")
		switch {
		case cmdStr == "echo ok":
			m.probeCalls++
			if m.probeHook != nil {
				if err := m.probeHook(m.probeCalls, serial); err != nil {
					return nil, []byte(err.Error()), err
				}
			}
			return []byte("ok\n"), nil, nil
		case strings.HasPrefix(cmdStr, "mkdir -p "):
			return nil, nil, nil
		case strings.HasPrefix(cmdStr, "TZ=UTC0 touch -m -t "):
			after := strings.TrimPrefix(cmdStr, "TZ=UTC0 touch -m -t ")
			parts := strings.SplitN(after, " ", 2)
			if len(parts) == 2 {
				if parsed, parseErr := time.ParseInLocation("200601021504.05", parts[0], time.UTC); parseErr == nil {
					target := unquoteShell(strings.TrimSpace(parts[1]))
					if vf, ok := m.files[target]; ok {
						vf.mtimeSec = parsed.Unix()
					}
				}
			}
			return nil, nil, nil
		case strings.Contains(cmdStr, "getprop "):
			m.propsCalls++
			if m.propsHook != nil {
				return m.propsHook(m.propsCalls)
			}
			return []byte(m.propsOut), nil, nil
		case strings.Contains(cmdStr, "pm list packages") && strings.Contains(cmdStr, "--show-versioncode"):
			return []byte(m.pmModernOut), nil, m.pmModernErr
		case strings.Contains(cmdStr, "pm list packages -s"):
			return []byte(m.pmSystemOut), nil, nil
		case strings.Contains(cmdStr, "pm list packages"):
			return []byte(m.pmLegacyOut), nil, m.pmLegacyErr
		case strings.HasPrefix(cmdStr, "find "):
			m.lastScanCmd = cmdStr
			scanRoot := "/sdcard"
			if afterFind, ok := strings.CutPrefix(cmdStr, "find "); ok {
				endIdx := strings.Index(afterFind, ` \(`)
				if endIdx < 0 {
					endIdx = strings.Index(afterFind, " -type f")
				}
				if endIdx > 0 {
					quoted := strings.TrimSpace(afterFind[:endIdx])
					target := unquoteShell(quoted)
					scanRoot = strings.TrimSuffix(target, "/.")
					if scanRoot == "" {
						scanRoot = "/"
					}
				}
			}
			cleanRoot := path.Clean(scanRoot)
			prefix := cleanRoot + "/"
			if cleanRoot == "/" {
				prefix = "/"
			}
			var out strings.Builder
			for p, vf := range m.files {
				if !strings.HasPrefix(p, prefix) {
					continue
				}
				statPath := cleanRoot + "/./" + strings.TrimPrefix(p, prefix)
				if cleanRoot == "/" {
					statPath = "/./" + strings.TrimPrefix(p, "/")
				}
				mode := vf.mode
				if mode == "" {
					mode = "660"
				}
				size := int64(len(vf.data))
				if vf.reportedSize > 0 {
					size = vf.reportedSize
				}
				fmt.Fprintf(&out, "%d %d %s %s\n", size, vf.mtimeSec, mode, statPath)
			}
			if !m.scanTruncate {
				rc := m.scanExitCode
				if rc == 0 && m.scanErr != nil {
					rc = 1
				}
				fmt.Fprintf(&out, "__DS_SCAN_EOF__:%d\n", rc)
			}
			return []byte(out.String()), []byte(m.scanWarnings), m.scanErr
		}
	}
	return nil, nil, fmt.Errorf("unexpected mock adb Run call: %v", args)
}

func (m *mockRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	m.mu.Lock()
	serial := ""
	rest := args
	if len(rest) >= 2 && rest[0] == "-s" {
		serial = rest[1]
		rest = rest[2:]
	}
	if len(rest) >= 2 && rest[0] == "exec-out" {
		m.streamCount++
		callNum := m.streamCount
		cmdStr := rest[1]
		const framedPrefix = `sh -c 'if err=$( ( : <"$1" ) 2>&1 ); then printf "__DS_OK__\n"; cat -- "$1" 2>/dev/null; else printf "__DS_ERR__:%s\n" "$err"; exit 1; fi' _ `
		if strings.HasPrefix(cmdStr, framedPrefix) {
			remotePath := unquoteShell(strings.TrimPrefix(cmdStr, framedPrefix))
			hook := m.streamHook
			vf, ok := m.files[remotePath]
			m.mu.Unlock()

			if hook != nil {
				if rc, waitFn, err, handled := hook(ctx, serial, remotePath, callNum); handled {
					return rc, waitFn, err
				}
			}
			if !ok {
				msg := fmt.Sprintf("__DS_ERR__:sh: can't open '%s': No such file or directory\n", remotePath)
				return io.NopCloser(strings.NewReader(msg)), func() ([]byte, error) {
					return nil, errors.New("exit status 1")
				}, nil
			}
			if vf.openErr != "" {
				msg := fmt.Sprintf("__DS_ERR__:%s\n", vf.openErr)
				return io.NopCloser(strings.NewReader(msg)), func() ([]byte, error) {
					return nil, errors.New("exit status 1")
				}, nil
			}
			if vf.catErr != nil {
				if isFatalADBDisconnectErr(vf.catErr) {
					return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) {
						return nil, vf.catErr
					}, nil
				}
				return io.NopCloser(strings.NewReader("__DS_OK__\n")), func() ([]byte, error) {
					return []byte("cat: vanished during pull\n"), vf.catErr
				}, nil
			}
			payload := make([]byte, 0, len("__DS_OK__\n")+len(vf.data))
			payload = append(payload, "__DS_OK__\n"...)
			payload = append(payload, vf.data...)
			return io.NopCloser(bytes.NewReader(payload)), func() ([]byte, error) {
				return nil, nil
			}, nil
		}
	}
	m.mu.Unlock()
	return nil, nil, fmt.Errorf("unexpected mock adb Stream call: %v", args)
}

func unquoteShell(q string) string {
	if len(q) >= 2 && q[0] == '\'' && q[len(q)-1] == '\'' {
		inner := q[1 : len(q)-1]
		return strings.ReplaceAll(inner, `'\''`, "'")
	}
	return q
}

func TestShellQuote(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"/sdcard/DCIM/a.jpg", "'/sdcard/DCIM/a.jpg'"},
		{"/sdcard/My Photos/IMG (1).jpg", "'/sdcard/My Photos/IMG (1).jpg'"},
		{"/sdcard/Bob's $HOME/照片.jpg", `'/sdcard/Bob'\''s $HOME/照片.jpg'`},
	}
	for _, tc := range cases {
		if got := ShellQuote(tc.in); got != tc.want {
			t.Fatalf("ShellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestListAndResolveDevices(t *testing.T) {
	ctx := context.Background()

	// Daemon noise + single ready device.
	m := &mockRunner{
		devicesOut: "* daemon not running; starting now at tcp:5037\r\n" +
			"* daemon started successfully\r\n" +
			"List of devices attached\r\n" +
			"FINDX6SERIAL\tdevice usb:1-1 product:PGEM10 model:PGEM10 device:OP5929L1 transport_id:4\r\n\r\n",
	}
	c := NewClientWithRunner(m)

	devs, err := c.ListDevices(ctx)
	if err != nil {
		t.Fatalf("ListDevices failed: %v", err)
	}
	if len(devs) != 1 || devs[0].Serial != "FINDX6SERIAL" || devs[0].Model != "PGEM10" {
		t.Fatalf("unexpected devices: %+v", devs)
	}

	dev, err := c.ResolveDevice(ctx, "")
	if err != nil || dev.Serial != "FINDX6SERIAL" {
		t.Fatalf("ResolveDevice failed: dev=%+v err=%v", dev, err)
	}

	// Unauthorized guidance.
	m.devicesOut = "List of devices attached\nABC123\tunauthorized transport_id:1\n"
	if _, err := c.ResolveDevice(ctx, ""); err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("expected unauthorized error, got: %v", err)
	}

	// Multiple ready devices require --serial.
	m.devicesOut = "List of devices attached\nDEV1\tdevice model:A\nDEV2\tdevice model:B\n"
	if _, err := c.ResolveDevice(ctx, ""); err == nil || !strings.Contains(err.Error(), "--serial") {
		t.Fatalf("expected multi-device ambiguity error, got: %v", err)
	}
	if d, err := c.ResolveDevice(ctx, "DEV2"); err != nil || d.Serial != "DEV2" {
		t.Fatalf("explicit serial resolution failed: d=%+v err=%v", d, err)
	}
}

func TestScanRemoteFilesAndExcludes(t *testing.T) {
	ctx := context.Background()
	m := &mockRunner{
		files: map[string]*virtualFile{
			"/sdcard/DCIM/Camera/照片 2026 (1).jpg":         {data: []byte("jpg"), mtimeSec: 1700000100, mode: "660"},
			"/sdcard/Documents/Bob's \"Notes\".txt":        {data: []byte("txt"), mtimeSec: 1700000200, mode: "644"},
			"/sdcard/DCIM/.thumbnails/thumb_001.jpg":       {data: []byte("thumb"), mtimeSec: 1700000300, mode: "660"},
			"/sdcard/Download/pending.tmp":                 {data: []byte("tmp"), mtimeSec: 1700000400, mode: "660"},
			"/sdcard/Download/cache":                       {data: []byte("c1"), mtimeSec: 1700000410, mode: "660"},
			"/sdcard/Download/Cache":                       {data: []byte("c2"), mtimeSec: 1700000420, mode: "660"},
			"/sdcard/Download/.cache":                      {data: []byte("c3"), mtimeSec: 1700000430, mode: "660"},
			"/sdcard/Download/.Cache":                      {data: []byte("c4"), mtimeSec: 1700000440, mode: "660"},
			"/sdcard/Pictures/Cache/img.png":               {data: []byte("c5"), mtimeSec: 1700000450, mode: "660"},
			"/sdcard/Pictures/.cache/img2.png":             {data: []byte("c6"), mtimeSec: 1700000460, mode: "660"},
			"/sdcard/Documents/mycache.txt":                {data: []byte("keep"), mtimeSec: 1700000470, mode: "644"},
			"/sdcard/Android/media/com.tencent.mm/vid.mp4": {data: []byte("mp4"), mtimeSec: 1700000500, mode: "660"},
		},
		scanWarnings: "find: /sdcard/Android/data: Permission denied\n",
		scanErr:      errors.New("exit status 1"),
	}
	c := NewClientWithRunner(m)

	files, warnings, err := c.ScanRemoteFiles(ctx, "SER1", "/sdcard", DefaultExcludes())
	if err != nil {
		t.Fatalf("ScanRemoteFiles failed: %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "Permission denied") {
		t.Fatalf("expected partial scan warning, got: %v", warnings)
	}
	if len(files) != 4 {
		t.Fatalf("expected 4 non-excluded files, got %d: %+v", len(files), files)
	}

	gotPaths := []string{files[0].RelPath, files[1].RelPath, files[2].RelPath, files[3].RelPath}
	wantPaths := []string{
		"Android/media/com.tencent.mm/vid.mp4",
		"DCIM/Camera/照片 2026 (1).jpg",
		"Documents/Bob's \"Notes\".txt",
		"Documents/mycache.txt",
	}
	for i := range wantPaths {
		if gotPaths[i] != wantPaths[i] {
			t.Fatalf("path[%d] = %q, want %q", i, gotPaths[i], wantPaths[i])
		}
	}
}

func TestListInstalledAppsAndFallback(t *testing.T) {
	ctx := context.Background()
	m := &mockRunner{
		pmModernOut: "package:com.tencent.mm  installer=com.heytap.market versionCode:2740\r\n" +
			"package:org.example.app versionCode:100 installer=null\r\n",
	}
	c := NewClientWithRunner(m)

	apps, err := c.ListInstalledApps(ctx, "SER1", false)
	if err != nil {
		t.Fatalf("ListInstalledApps modern failed: %v", err)
	}
	if len(apps) != 2 {
		t.Fatalf("expected 2 apps, got %d", len(apps))
	}
	if apps[0].PackageName != "com.tencent.mm" || apps[0].VersionCode != "2740" || apps[0].Installer != "com.heytap.market" {
		t.Fatalf("unexpected app[0]: %+v", apps[0])
	}
	if apps[1].PackageName != "org.example.app" || apps[1].Installer != "" {
		t.Fatalf("unexpected app[1]: %+v", apps[1])
	}

	// Simulate older Android rejecting --show-versioncode -> fallback to `pm list packages -i`.
	m.pmModernOut = ""
	m.pmModernErr = errors.New("Error: Unknown option: --show-versioncode")
	m.pmLegacyOut = "package:com.legacy.tool installer=com.android.vending\n"
	apps2, err := c.ListInstalledApps(ctx, "SER1", false)
	if err != nil {
		t.Fatalf("ListInstalledApps fallback failed: %v", err)
	}
	if len(apps2) != 1 || apps2[0].PackageName != "com.legacy.tool" || apps2[0].Installer != "com.android.vending" {
		t.Fatalf("unexpected fallback apps: %+v", apps2)
	}
}

func TestBackupDeviceFullIncrementalAndErrors(t *testing.T) {
	ctx := context.Background()
	repoRoot := t.TempDir()
	restoreRoot := t.TempDir()

	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("adb-test-salt-16"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	r, err := repo.Init(repoRoot, "pw", &repo.InitOptions{
		Chunker:     chunker.Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768},
		MaxPackSize: 1024 * 1024,
		KDFParams:   &kdf,
	})
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	largeBin := makeRandomPayload(256*1024, 33)
	noteText := []byte("Oppo Find X6 Pro 备份测试内容")

	m := &mockRunner{
		devicesOut: "List of devices attached\nX6SERIAL\tdevice product:PGEM10 model:PGEM10 device:OP5929L1\n",
		propsOut: strings.Join([]string{
			"OPPO",
			"PGEM10",
			"Find X6 Pro",
			"OPPO Find X6 Pro",
			"15",
			"35",
			"OPPO/PGEM10/OP5929L1",
		}, "\n"+propSeparator+"\n"),
		pmModernOut: "package:com.tencent.mm installer=com.heytap.market versionCode:2740\n",
		files: map[string]*virtualFile{
			"/sdcard/DCIM/Camera/video.bin":  {data: largeBin, mtimeSec: 1700001000, mode: "660"},
			"/sdcard/Documents/我的笔记 01.txt":  {data: noteText, mtimeSec: 1700001001, mode: "644"},
			"/sdcard/DCIM/.thumbnails/t.jpg": {data: []byte("skip"), mtimeSec: 1700001002, mode: "660"},
		},
	}
	client := NewClientWithRunner(m)

	// 1. Full ADB backup.
	res1, err := BackupDevice(ctx, client, r, BackupOptions{
		Excludes:    DefaultExcludes(),
		Concurrency: 4,
		IncludeApps: true,
		SkipErrors:  true,
	})
	if err != nil {
		t.Fatalf("BackupDevice #1 failed: %v", err)
	}
	if res1.Snapshot.Source != "adb" || res1.Snapshot.DeviceModel != "OPPO Find X6 Pro" {
		t.Fatalf("unexpected snapshot #1 metadata: %+v", res1.Snapshot)
	}
	if res1.Snapshot.Stats.TotalFiles != 2 || res1.Snapshot.Stats.ChangedFiles != 2 {
		t.Fatalf("unexpected snapshot #1 stats: %+v", res1.Snapshot.Stats)
	}

	// Verify installed_apps structured blob.
	appsRef, ok := res1.Snapshot.Structured["installed_apps"]
	if !ok {
		t.Fatalf("missing installed_apps structured entry")
	}
	var appsBuf bytes.Buffer
	if err := r.ReadChunksTo(appsRef.Chunks, appsRef.ContentHash, &appsBuf); err != nil {
		t.Fatalf("ReadChunksTo installed_apps failed: %v", err)
	}
	var decodedApps []InstalledApp
	if err := json.Unmarshal(appsBuf.Bytes(), &decodedApps); err != nil || len(decodedApps) != 1 || decodedApps[0].PackageName != "com.tencent.mm" {
		t.Fatalf("unexpected decoded installed_apps: %s err=%v", appsBuf.String(), err)
	}

	// Restore snap1 and compare byte-for-byte.
	restored1 := filepath.Join(restoreRoot, "r1")
	if err := repo.RestoreSnapshot(r, res1.Snapshot.ID, restored1); err != nil {
		t.Fatalf("RestoreSnapshot #1 failed: %v", err)
	}
	gotBin1, err := os.ReadFile(filepath.Join(restored1, "DCIM", "Camera", "video.bin"))
	if err != nil || !bytes.Equal(gotBin1, largeBin) {
		t.Fatalf("restored snap1 video.bin mismatch: err=%v", err)
	}
	gotNote1, err := os.ReadFile(filepath.Join(restored1, "Documents", "我的笔记 01.txt"))
	if err != nil || !bytes.Equal(gotNote1, noteText) {
		t.Fatalf("restored snap1 note mismatch: err=%v", err)
	}

	// 2. Incremental ADB backup with no changes -> 0 exec-out streams.
	m.mu.Lock()
	m.streamCount = 0
	m.mu.Unlock()

	res2, err := BackupDevice(ctx, client, r, BackupOptions{
		Excludes:    DefaultExcludes(),
		Concurrency: 4,
		IncludeApps: true,
		SkipErrors:  true,
	})
	if err != nil {
		t.Fatalf("BackupDevice #2 failed: %v", err)
	}
	m.mu.Lock()
	streams2 := m.streamCount
	m.mu.Unlock()
	if streams2 != 0 {
		t.Fatalf("expected 0 exec-out streams on unchanged incremental backup, got %d", streams2)
	}
	if res2.Snapshot.Stats.UnchangedFiles != 2 || res2.Snapshot.Stats.ChangedFiles != 0 || res2.Snapshot.Stats.UploadedBytes != 0 {
		t.Fatalf("unexpected snap2 stats: %+v", res2.Snapshot.Stats)
	}

	// 3. Modify 128 bytes near start of video.bin, add a new file, and simulate a vanished file.
	modifiedBin := append([]byte(nil), largeBin...)
	for i := 0; i < 128; i++ {
		modifiedBin[800+i] ^= 0x5A
	}
	m.mu.Lock()
	m.files["/sdcard/DCIM/Camera/video.bin"] = &virtualFile{data: modifiedBin, mtimeSec: 1700002000, mode: "660"}
	m.files["/sdcard/Download/new_doc.pdf"] = &virtualFile{data: []byte("%PDF-1.7 test"), mtimeSec: 1700002005, mode: "644"}
	m.files["/sdcard/Download/vanished.tmp_keep"] = &virtualFile{data: []byte("gone"), mtimeSec: 1700002010, mode: "644", catErr: errors.New("exit status 1")}
	m.mu.Unlock()

	res3, err := BackupDevice(ctx, client, r, BackupOptions{
		Excludes:    DefaultExcludes(),
		Concurrency: 4,
		IncludeApps: true,
		SkipErrors:  true,
	})
	if err != nil {
		t.Fatalf("BackupDevice #3 failed: %v", err)
	}
	if res3.SkippedFiles != 1 || len(res3.Warnings) == 0 {
		t.Fatalf("expected 1 skipped vanished file with warning, got skipped=%d warnings=%v", res3.SkippedFiles, res3.Warnings)
	}
	if res3.Snapshot.Stats.UnchangedFiles != 1 || res3.Snapshot.Stats.ChangedFiles != 2 {
		t.Fatalf("unexpected snap3 changed/unchanged counts: %+v", res3.Snapshot.Stats)
	}
	if res3.Snapshot.Stats.ReusedChunks == 0 || res3.Snapshot.Stats.DedupSavedBytes <= 0 {
		t.Fatalf("expected FastCDC chunk reuse and dedup savings in snap3: %+v", res3.Snapshot.Stats)
	}

	restored3 := filepath.Join(restoreRoot, "r3")
	if err := repo.RestoreSnapshot(r, res3.Snapshot.ID, restored3); err != nil {
		t.Fatalf("RestoreSnapshot #3 failed: %v", err)
	}
	gotBin3, err := os.ReadFile(filepath.Join(restored3, "DCIM", "Camera", "video.bin"))
	if err != nil || !bytes.Equal(gotBin3, modifiedBin) {
		t.Fatalf("restored snap3 video.bin mismatch: err=%v", err)
	}
	gotPDF, err := os.ReadFile(filepath.Join(restored3, "Download", "new_doc.pdf"))
	if err != nil || string(gotPDF) != "%PDF-1.7 test" {
		t.Fatalf("restored snap3 new_doc.pdf mismatch: err=%v", err)
	}
}

func makeRandomPayload(size int, seed int64) []byte {
	rng := rand.New(rand.NewSource(seed))
	b := make([]byte, size)
	_, _ = rng.Read(b)
	return b
}

func TestWiFiADBPairConnectDisconnectAndMDNS(t *testing.T) {
	m := &mockRunner{
		pairOut:       "Successfully paired to 192.168.1.42:41523 [guid=adb-findx6]",
		connectOut:    "connected to 192.168.1.42:37099",
		disconnectOut: "disconnected 192.168.1.42:37099",
		mdnsOut: `List of discovered mdns services
adb-findx6-pair	_adb-tls-pairing._tcp	192.168.1.42:41523
adb-findx6-conn	_adb-tls-connect._tcp.	192.168.1.42:37099
`,
	}
	client := NewClientWithRunner(m)
	ctx := context.Background()

	services, err := client.DiscoverMDNS(ctx)
	if err != nil {
		t.Fatalf("DiscoverMDNS failed: %v", err)
	}
	if len(services) != 2 {
		t.Fatalf("expected 2 mdns services, got %d (%+v)", len(services), services)
	}
	if services[0].Role != "pair" || services[0].Address != "192.168.1.42:41523" {
		t.Fatalf("unexpected pair service: %+v", services[0])
	}
	if services[1].Role != "connect" || services[1].Address != "192.168.1.42:37099" {
		t.Fatalf("unexpected connect service: %+v", services[1])
	}

	pairOut, err := client.Pair(ctx, " 192.168.1.42:41523 ", " 482910 ")
	if err != nil || !strings.Contains(pairOut, "Successfully paired") {
		t.Fatalf("Pair failed: out=%q err=%v", pairOut, err)
	}

	connOut, err := client.Connect(ctx, "192.168.1.42:37099")
	if err != nil || !strings.Contains(connOut, "connected to") {
		t.Fatalf("Connect failed: out=%q err=%v", connOut, err)
	}

	discOut, err := client.Disconnect(ctx, "192.168.1.42:37099")
	if err != nil || !strings.Contains(discOut, "disconnected") {
		t.Fatalf("Disconnect failed: out=%q err=%v", discOut, err)
	}

	// Verify adb connect exit-0 failure text quirk is caught as an error.
	m.mu.Lock()
	m.connectOut = "failed to connect to '192.168.1.42:37099': Connection refused"
	m.mu.Unlock()
	if _, err := client.Connect(ctx, "192.168.1.42:37099"); err == nil {
		t.Fatal("expected error when adb connect returns exit 0 with failure text")
	}

	// Verify flag injection and invalid addresses/codes are rejected before spawning adb.
	for _, badAddr := range []string{"", "192.168.1.42", "--help:5555", "-s:5555", "192.168.1.42:99999"} {
		if _, err := client.Connect(ctx, badAddr); err == nil {
			t.Fatalf("expected invalid address %q to be rejected", badAddr)
		}
	}
	if _, err := client.Pair(ctx, "192.168.1.42:41523", "-evil"); err == nil {
		t.Fatal("expected pairing code starting with '-' to be rejected")
	}

	// Verify InstallAPK succeeds on valid .apk and rejects missing/failure cases.
	tmpAPK := filepath.Join(t.TempDir(), "companion.apk")
	if err := os.WriteFile(tmpAPK, []byte("PK\x03\x04"), 0o600); err != nil {
		t.Fatalf("write tmp apk: %v", err)
	}
	m.mu.Lock()
	m.installOut = "Performing Streamed Install\nSuccess"
	m.mu.Unlock()
	if out, err := client.InstallAPK(ctx, "192.168.1.42:37099", tmpAPK); err != nil || !strings.Contains(out, "Success") {
		t.Fatalf("InstallAPK failed: out=%q err=%v", out, err)
	}
	if _, err := client.InstallAPK(ctx, "192.168.1.42:37099", filepath.Join(t.TempDir(), "missing.apk")); err == nil {
		t.Fatal("expected error for missing APK")
	}
}

func TestIncrementalAcrossUSBAndWifiADB(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "vault.shadowrepo")

	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("adb-test-salt-16"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	r, err := repo.Init(repoDir, "pw", &repo.InitOptions{
		Chunker:     chunker.Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768},
		MaxPackSize: 1024 * 1024,
		KDFParams:   &kdf,
	})
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	m := &mockRunner{
		devicesOut: "List of devices attached\nX6SERIAL\tdevice product:PGEM10 model:PGEM10 device:OP5929L1\n",
		propsOut: strings.Join([]string{
			"OPPO",
			"PGEM10",
			"Find X6 Pro",
			"OPPO Find X6 Pro",
			"15",
			"35",
			"OPPO/PGEM10/OP5929L1",
			"X6SERIAL",
			"X6SERIAL",
		}, "\n"+propSeparator+"\n"),
		files: map[string]*virtualFile{
			"/sdcard/DCIM/Camera/IMG_001.jpg": {data: []byte("photo-bytes-1"), mtimeSec: 1700002000, mode: "660"},
			"/sdcard/Documents/readme.txt":    {data: []byte("doc-bytes-1"), mtimeSec: 1700002001, mode: "644"},
		},
	}
	client := NewClientWithRunner(m)

	// 1. Initial backup over USB transport.
	res1, err := BackupDevice(ctx, client, r, BackupOptions{
		Excludes:    DefaultExcludes(),
		Concurrency: 2,
		SkipErrors:  true,
	})
	if err != nil {
		t.Fatalf("USB BackupDevice failed: %v", err)
	}
	if res1.Snapshot.DeviceID != "X6SERIAL" || res1.Snapshot.Stats.ChangedFiles != 2 {
		t.Fatalf("unexpected USB snapshot: %+v", res1.Snapshot)
	}

	// 2. Switch to Wi-Fi ADB (IP:port transport serial) with the same ro.serialno -> 0 files streamed.
	m.mu.Lock()
	m.devicesOut = "List of devices attached\n192.168.1.50:37891\tdevice product:PGEM10 model:PGEM10 device:OP5929L1\n"
	m.streamCount = 0
	m.mu.Unlock()

	res2, err := BackupDevice(ctx, client, r, BackupOptions{
		Excludes:    DefaultExcludes(),
		Concurrency: 2,
		SkipErrors:  true,
	})
	if err != nil {
		t.Fatalf("Wi-Fi BackupDevice failed: %v", err)
	}
	m.mu.Lock()
	streams := m.streamCount
	m.mu.Unlock()
	if streams != 0 {
		t.Fatalf("expected 0 exec-out streams when switching from USB to Wi-Fi ADB, got %d", streams)
	}
	if res2.Snapshot.DeviceID != "X6SERIAL" || res2.Snapshot.ParentID != res1.Snapshot.ID {
		t.Fatalf("expected stable DeviceID and ParentID=%s, got DeviceID=%s ParentID=%s", res1.Snapshot.ID, res2.Snapshot.DeviceID, res2.Snapshot.ParentID)
	}
	if res2.Snapshot.Stats.UnchangedFiles != 2 || res2.Snapshot.Stats.ChangedFiles != 0 {
		t.Fatalf("unexpected Wi-Fi incremental stats: %+v", res2.Snapshot.Stats)
	}

	// 3. Verify legacy mDNS snapshot IDs ("adb-<hw>-<suffix>._adb-tls-connect._tcp") also resolve as baseline.
	if extractMDNSSerial("adb-X6SERIAL-abc123._adb-tls-connect._tcp") != "X6SERIAL" {
		t.Fatalf("extractMDNSSerial failed to parse mDNS transport serial")
	}
}

func TestRestoreToDeviceSkipAndOverwrite(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "vault.shadowrepo")

	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("adb-restore-16b!"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	r, err := repo.Init(repoDir, "pw", &repo.InitOptions{
		Chunker:     chunker.Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768},
		MaxPackSize: 1024 * 1024,
		KDFParams:   &kdf,
	})
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	resImg, err := r.PutStream(bytes.NewReader([]byte("new-photo-bytes")))
	if err != nil {
		t.Fatalf("PutStream img failed: %v", err)
	}
	resDoc, err := r.PutStream(bytes.NewReader([]byte("doc-content")))
	if err != nil {
		t.Fatalf("PutStream doc failed: %v", err)
	}
	snap := &repo.Snapshot{
		ID:       "20261121T120000Z-aaaa1111",
		DeviceID: "X6SERIAL",
		Source:   "adb",
		Files: []repo.FileEntry{
			{Path: "DCIM/Camera/a.jpg", Size: resImg.TotalBytes, MtimeNs: 1700000111 * int64(time.Second), Chunks: resImg.Chunks, ContentHash: resImg.ContentHash},
			{Path: "Documents/b.txt", Size: resDoc.TotalBytes, MtimeNs: 1700000222 * int64(time.Second), Chunks: resDoc.Chunks, ContentHash: resDoc.ContentHash},
		},
	}
	if err := r.WriteSnapshot(snap); err != nil {
		t.Fatalf("WriteSnapshot failed: %v", err)
	}

	m := &mockRunner{
		devicesOut: "List of devices attached\nX6SERIAL\tdevice product:PGEM10 model:PGEM10\n",
		files: map[string]*virtualFile{
			"/sdcard/Restored/DCIM/Camera/a.jpg": {data: []byte("existing-on-phone"), mtimeSec: 1700001000, mode: "660"},
		},
	}
	client := NewClientWithRunner(m)

	// 1. Skip mode preserves existing remote file and pushes only missing selected entries.
	resSkip, err := RestoreToDevice(ctx, client, r, RestoreOptions{
		SnapshotID: snap.ID,
		RemoteRoot: "/sdcard/Restored",
		Paths:      []string{"DCIM", "Documents/b.txt"},
		Conflict:   "skip",
	})
	if err != nil {
		t.Fatalf("RestoreToDevice skip failed: %v", err)
	}
	if resSkip.RestoredFiles != 1 || resSkip.SkippedFiles != 1 {
		t.Fatalf("unexpected skip result: %+v", resSkip)
	}
	if string(m.files["/sdcard/Restored/DCIM/Camera/a.jpg"].data) != "existing-on-phone" {
		t.Fatalf("skip mode overwrote existing remote file")
	}
	if string(m.files["/sdcard/Restored/Documents/b.txt"].data) != "doc-content" {
		t.Fatalf("missing remote file was not pushed")
	}
	if m.files["/sdcard/Restored/Documents/b.txt"].mtimeSec != 1700000222 {
		t.Fatalf("expected pushed mtime 1700000222, got %d", m.files["/sdcard/Restored/Documents/b.txt"].mtimeSec)
	}

	// 2. Overwrite mode replaces existing remote file and preserves mtime.
	resOver, err := RestoreToDevice(ctx, client, r, RestoreOptions{
		SnapshotID: snap.ID,
		RemoteRoot: "/sdcard/Restored",
		Paths:      []string{"DCIM/Camera/a.jpg"},
		Conflict:   "overwrite",
	})
	if err != nil {
		t.Fatalf("RestoreToDevice overwrite failed: %v", err)
	}
	if resOver.RestoredFiles != 1 || resOver.SkippedFiles != 0 {
		t.Fatalf("unexpected overwrite result: %+v", resOver)
	}
	if string(m.files["/sdcard/Restored/DCIM/Camera/a.jpg"].data) != "new-photo-bytes" {
		t.Fatalf("overwrite mode did not replace remote file")
	}
	if m.files["/sdcard/Restored/DCIM/Camera/a.jpg"].mtimeSec != 1700000111 {
		t.Fatalf("expected overwritten mtime 1700000111, got %d", m.files["/sdcard/Restored/DCIM/Camera/a.jpg"].mtimeSec)
	}

	// 3. Reject unsafe remote root outside /sdcard.
	if _, err := RestoreToDevice(ctx, client, r, RestoreOptions{
		SnapshotID: snap.ID,
		RemoteRoot: "/data/local/tmp",
	}); err == nil {
		t.Fatal("expected unsafe remote_root outside /sdcard to fail")
	}
}

type captureShellRunner struct {
	cmds []string
}

func (c *captureShellRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	c.cmds = append(c.cmds, strings.Join(args, " "))
	return []byte("Starting: Intent { act=com.droidshadow.companion.ACTION_RESTORE_PERSONAL }"), nil, nil
}

func (c *captureShellRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) { return nil, nil }, nil
}

func TestTriggerCompanionRestore(t *testing.T) {
	capRunner := &captureShellRunner{}
	client := NewClientWithRunner(capRunner)
	ctx := context.Background()

	id := DeviceIdentity{
		HardwareDeviceID: "X6SERIAL",
		DeviceModel:      "OPPO Find X6 Pro",
	}
	err := client.TriggerCompanionRestore(ctx, "X6SERIAL", 8765, "tok'sec", "snap-001", []string{"contacts", "sms", "contacts"}, "flt-abc", 2, id)
	if err != nil {
		t.Fatalf("TriggerCompanionRestore failed: %v", err)
	}
	if len(capRunner.cmds) != 1 {
		t.Fatalf("expected 1 adb invocation, got %d", len(capRunner.cmds))
	}
	got := capRunner.cmds[0]
	if !strings.Contains(got, "ACTION_RESTORE_PERSONAL") ||
		!strings.Contains(got, "--es snapshot_id 'snap-001'") ||
		!strings.Contains(got, "--es kinds 'contacts,sms'") ||
		!strings.Contains(got, "--es filter_id 'flt-abc'") ||
		!strings.Contains(got, "--ei selected_count 2") ||
		!strings.Contains(got, "--es hardware_device_id 'X6SERIAL'") ||
		!strings.Contains(got, "--es hardware_device_model 'OPPO Find X6 Pro'") {
		t.Fatalf("unexpected am start command: %s", got)
	}

	if err := client.TriggerCompanionRestore(ctx, "X6SERIAL", 8765, "", "bad;id", []string{"contacts"}, "", 0, DeviceIdentity{}); err == nil {
		t.Fatal("expected invalid snapshot_id to fail")
	}
	if err := client.TriggerCompanionRestore(ctx, "X6SERIAL", 8765, "", "snap-001", []string{"bogus"}, "", 0, DeviceIdentity{}); err == nil {
		t.Fatal("expected unsupported kind to fail")
	}
	if err := client.TriggerCompanionRestore(ctx, "X6SERIAL", 8765, "", "snap-001", []string{"contacts"}, "bad;flt", 1, DeviceIdentity{}); err == nil {
		t.Fatal("expected invalid filter_id to fail")
	}
	if err := client.TriggerCompanionRestore(ctx, "X6SERIAL", 8765, "", "snap-001", []string{"contacts"}, "", 0, DeviceIdentity{HardwareDeviceID: "-evil"}); err == nil {
		t.Fatal("expected flag-like hardware_device_id to fail")
	}
	if err := client.TriggerCompanionRestore(ctx, "X6SERIAL", 8765, "", "snap-001", []string{"contacts"}, "", 0, DeviceIdentity{HardwareDeviceID: "bad;id"}); err == nil {
		t.Fatal("expected shell metacharacter hardware_device_id to fail")
	}
	if err := client.TriggerCompanionRestore(ctx, "X6SERIAL", 8765, "", "snap-001", []string{"contacts"}, "", 0, DeviceIdentity{DeviceModel: "--flag"}); err == nil {
		t.Fatal("expected flag-like hardware_device_model to fail")
	}
	if err := client.TriggerCompanionRestore(ctx, "X6SERIAL", 8765, "", "snap-001", []string{"contacts"}, "", 0, DeviceIdentity{DeviceModel: "bad\nmodel"}); err == nil {
		t.Fatal("expected control-character hardware_device_model to fail")
	}
}

func TestTriggerCompanionSyncIntentExtras(t *testing.T) {
	capRunner := &captureShellRunner{}
	client := NewClientWithRunner(capRunner)
	ctx := context.Background()

	err := client.TriggerCompanionSync(ctx, "X6SERIAL", 8765, "tok123", DeviceIdentity{
		HardwareDeviceID: "X6SERIAL",
		DeviceModel:      "Bob's $Phone (5G)",
	})
	if err != nil {
		t.Fatalf("TriggerCompanionSync failed: %v", err)
	}
	if len(capRunner.cmds) != 1 {
		t.Fatalf("expected 1 adb invocation, got %d", len(capRunner.cmds))
	}
	got := capRunner.cmds[0]
	if !strings.Contains(got, "ACTION_SYNC_NOW") ||
		!strings.Contains(got, "--es token 'tok123'") ||
		!strings.Contains(got, "--es hardware_device_id 'X6SERIAL'") ||
		!strings.Contains(got, `--es hardware_device_model 'Bob'\''s $Phone (5G)'`) {
		t.Fatalf("unexpected am start sync command: %s", got)
	}

	// Empty identity omits both hardware extras cleanly.
	capRunner.cmds = nil
	if err := client.TriggerCompanionSync(ctx, "X6SERIAL", 8765, "", DeviceIdentity{}); err != nil {
		t.Fatalf("TriggerCompanionSync empty identity failed: %v", err)
	}
	if len(capRunner.cmds) != 1 || strings.Contains(capRunner.cmds[0], "hardware_device_id") || strings.Contains(capRunner.cmds[0], "hardware_device_model") {
		t.Fatalf("expected hardware extras omitted when empty, got: %v", capRunner.cmds)
	}
	if !strings.Contains(capRunner.cmds[0], "--ei server_port 8765") || strings.Contains(capRunner.cmds[0], "prefer_lan") {
		t.Fatalf("expected USB sync to include server_port and omit prefer_lan, got: %s", capRunner.cmds[0])
	}

	// Wireless serial sets --ez prefer_lan true, and port <= 0 omits --ei server_port.
	capRunner.cmds = nil
	if err := client.TriggerCompanionSync(ctx, "192.168.5.205:41789", 8765, "tok", DeviceIdentity{}); err != nil {
		t.Fatalf("TriggerCompanionSync wireless failed: %v", err)
	}
	if len(capRunner.cmds) != 1 || !strings.Contains(capRunner.cmds[0], "--ez prefer_lan true") || !strings.Contains(capRunner.cmds[0], "--ei server_port 8765") {
		t.Fatalf("expected wireless sync with valid port to include both prefer_lan and server_port, got: %v", capRunner.cmds)
	}
	capRunner.cmds = nil
	if err := client.TriggerCompanionSync(ctx, "adb-c8dd2c1c-xyz._adb-tls-connect._tcp", 0, "tok", DeviceIdentity{}); err != nil {
		t.Fatalf("TriggerCompanionSync wireless no-port failed: %v", err)
	}
	if len(capRunner.cmds) != 1 || !strings.Contains(capRunner.cmds[0], "--ez prefer_lan true") || strings.Contains(capRunner.cmds[0], "--ei server_port") {
		t.Fatalf("expected port=0 wireless sync to omit server_port and include prefer_lan, got: %v", capRunner.cmds)
	}

	// Wireless restore also sets --ez prefer_lan true and omits server_port when port <= 0.
	capRunner.cmds = nil
	if err := client.TriggerCompanionRestore(ctx, "192.168.5.205:41789", 0, "tok", "snap-001", []string{"contacts"}, "", 0, DeviceIdentity{}); err != nil {
		t.Fatalf("TriggerCompanionRestore wireless no-port failed: %v", err)
	}
	if len(capRunner.cmds) != 1 || !strings.Contains(capRunner.cmds[0], "--ez prefer_lan true") || strings.Contains(capRunner.cmds[0], "--ei server_port") {
		t.Fatalf("expected port=0 wireless restore to omit server_port and include prefer_lan, got: %v", capRunner.cmds)
	}

	// Injection attempts must be rejected before invoking adb.
	capRunner.cmds = nil
	for _, bad := range []DeviceIdentity{
		{HardwareDeviceID: "-evil"},
		{HardwareDeviceID: "id with space"},
		{HardwareDeviceID: "id;rm -rf /"},
		{DeviceModel: "-evil"},
		{DeviceModel: "model\r\ninjected"},
	} {
		if err := client.TriggerCompanionSync(ctx, "X6SERIAL", 8765, "", bad); err == nil {
			t.Fatalf("expected invalid identity %+v to be rejected", bad)
		}
	}
	if len(capRunner.cmds) != 0 {
		t.Fatalf("expected 0 adb invocations for rejected identities, got %d", len(capRunner.cmds))
	}
}

func TestResolveHardwareSerial(t *testing.T) {
	if got := ResolveHardwareSerial("192.168.1.50:40222", DeviceInfo{HardwareSerial: "HW123"}); got != "HW123" {
		t.Fatalf("expected ro.serialno HW123, got %q", got)
	}
	if got := ResolveHardwareSerial("adb-HW456-xyz._adb-tls-connect._tcp", DeviceInfo{}); got != "HW456" {
		t.Fatalf("expected mDNS serial HW456, got %q", got)
	}
	if got := ResolveHardwareSerial("USB789", DeviceInfo{}); got != "USB789" {
		t.Fatalf("expected USB serial USB789, got %q", got)
	}
	if got := ResolveHardwareSerial("192.168.1.50:40222", DeviceInfo{}); got != "" {
		t.Fatalf("expected empty hardware serial for unresolvable host:port, got %q", got)
	}
	if got := ResolveHardwareSerial("192.168.1.50:40222", DeviceInfo{HardwareSerial: "-bad;serial"}); got != "" {
		t.Fatalf("expected unsafe hardware serial to be rejected, got %q", got)
	}
}

func TestRestoreToDeviceHashDedup(t *testing.T) {
	ctx := context.Background()
	repoDir := filepath.Join(t.TempDir(), "vault.shadowrepo")
	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("adb-hashdedup16!"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	r, err := repo.Init(repoDir, "pass", &repo.InitOptions{
		Chunker:     chunker.Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768},
		MaxPackSize: 1024 * 1024,
		KDFParams:   &kdf,
	})
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	imgBytes := []byte("same-photo-bytes")
	docBytes := []byte("original-txt-123")
	resImg, err := r.PutStream(bytes.NewReader(imgBytes))
	if err != nil {
		t.Fatalf("PutStream img failed: %v", err)
	}
	resDoc, err := r.PutStream(bytes.NewReader(docBytes))
	if err != nil {
		t.Fatalf("PutStream doc failed: %v", err)
	}

	snap := &repo.Snapshot{
		ID:        "snap-adb-hash-01",
		CreatedAt: time.Now().UTC(),
		DeviceID:  "X6SERIAL",
		Source:    "adb",
		Files: []repo.FileEntry{
			{Path: "DCIM/same.jpg", Size: resImg.TotalBytes, Chunks: resImg.Chunks, ContentHash: resImg.ContentHash},
			{Path: "Documents/mod.txt", Size: resDoc.TotalBytes, Chunks: resDoc.Chunks, ContentHash: resDoc.ContentHash},
		},
	}
	if err := r.WriteSnapshot(snap); err != nil {
		t.Fatalf("WriteSnapshot failed: %v", err)
	}

	// mod.txt on phone has the EXACT same byte length as docBytes, but different content.
	sameLenDifferent := bytes.Repeat([]byte("Z"), len(docBytes))
	m := &mockRunner{
		devicesOut: "List of devices attached\nX6SERIAL\tdevice product:PGEM10 model:PGEM10\n",
		files: map[string]*virtualFile{
			"/sdcard/Restored/DCIM/same.jpg":     {data: append([]byte(nil), imgBytes...), mtimeSec: 1700001000, mode: "660"},
			"/sdcard/Restored/Documents/mod.txt": {data: sameLenDifferent, mtimeSec: 1700001000, mode: "660"},
		},
	}
	client := NewClientWithRunner(m)

	// 1. Skip mode: identical same.jpg is silently skipped; same-size different mod.txt is skipped with a warning.
	resSkip, err := RestoreToDevice(ctx, client, r, RestoreOptions{
		SnapshotID: snap.ID,
		RemoteRoot: "/sdcard/Restored",
		Conflict:   "skip",
	})
	if err != nil {
		t.Fatalf("RestoreToDevice skip failed: %v", err)
	}
	if resSkip.RestoredFiles != 0 || resSkip.SkippedFiles != 2 || len(resSkip.Warnings) != 1 {
		t.Fatalf("unexpected skip hash dedup result: %+v", resSkip)
	}

	// 2. Overwrite mode: identical same.jpg is STILL skipped without pushing; modified mod.txt IS overwritten.
	resOver, err := RestoreToDevice(ctx, client, r, RestoreOptions{
		SnapshotID: snap.ID,
		RemoteRoot: "/sdcard/Restored",
		Conflict:   "overwrite",
	})
	if err != nil {
		t.Fatalf("RestoreToDevice overwrite failed: %v", err)
	}
	if resOver.RestoredFiles != 1 || resOver.SkippedFiles != 1 || len(resOver.Warnings) != 0 {
		t.Fatalf("unexpected overwrite hash dedup result: %+v", resOver)
	}
	if !bytes.Equal(m.files["/sdcard/Restored/Documents/mod.txt"].data, docBytes) {
		t.Fatalf("expected mod.txt to be overwritten with restored bytes")
	}
}

func TestScanRemoteFilesUsesXargsBatchedStat(t *testing.T) {
	m := &mockRunner{
		scanWarnings: "find: /sdcard/./Android/data: Permission denied\n",
		files: map[string]*virtualFile{
			"/sdcard/Download/report.pdf": {data: []byte("pdf-bytes"), mtimeSec: 1700001000, mode: "660"},
			"/sdcard/DCIM/photo 1.jpg":    {data: []byte("jpg-bytes"), mtimeSec: 1700002000, mode: "660"},
		},
	}
	client := NewClientWithRunner(m)

	// 1. Even when xargs exits 0 (scanErr == nil), partial stderr warnings from find are still surfaced.
	files, warnings, err := client.ScanRemoteFiles(context.Background(), "SER123", "/sdcard", nil)
	if err != nil {
		t.Fatalf("ScanRemoteFiles failed: %v", err)
	}
	wantCmd := `find '/sdcard/.' -type f -print0 | xargs -0 -n 100 stat -c '%s %Y %a %n'; rc=$?; printf '__DS_SCAN_EOF__:%d\n' "$rc"; exit "$rc"`
	if m.lastScanCmd != wantCmd {
		t.Fatalf("unexpected scan command:\n got: %s\nwant: %s", m.lastScanCmd, wantCmd)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 scanned files, got %d", len(files))
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "Permission denied") {
		t.Fatalf("expected permission warning to be preserved on exit 0, got: %v", warnings)
	}

	// 2. When the pipeline exits non-zero with non-empty stdout, ScanRemoteFiles still returns files + warnings.
	m.scanErr = errors.New("exit status 1")
	files2, warnings2, err := client.ScanRemoteFiles(context.Background(), "SER123", "/sdcard", nil)
	if err != nil {
		t.Fatalf("ScanRemoteFiles should tolerate partial error with stdout: %v", err)
	}
	if len(files2) != 2 || len(warnings2) != 1 {
		t.Fatalf("unexpected partial error scan result: files=%d warnings=%v", len(files2), warnings2)
	}
}

func TestListAndResolveDevicesPreferUSB(t *testing.T) {
	// 1. IsWirelessSerial checks
	for _, tc := range []struct {
		serial string
		want   bool
	}{
		{"R3CN90ABCDE", false},
		{"192.168.2.170:37399", true},
		{"adb-R3CN90ABCDE-xyz._adb-tls-connect._tcp", true},
		{"[::1]:5555", true},
		{"", false},
	} {
		if got := IsWirelessSerial(tc.serial); got != tc.want {
			t.Fatalf("IsWirelessSerial(%q) = %v, want %v", tc.serial, got, tc.want)
		}
	}

	// 2. ListDevices orders USB ahead of Wi-Fi stably and populates Transport;
	//    ResolveDevice("") auto-selects the single USB device when Wi-Fi devices are also attached.
	m := &mockRunner{
		devicesOut: strings.Join([]string{
			"List of devices attached",
			"192.168.2.170:37399    device product:PGEM10 model:PGEM10 device:OP5913L1 transport_id:4",
			"adb-R3CN90ABCDE-xyz._adb-tls-connect._tcp device product:PGEM10 model:PGEM10 device:OP5913L1 transport_id:5",
			"R3CN90ABCDE            device product:PGEM10 model:PGEM10 device:OP5913L1 transport_id:2",
		}, "\n"),
	}
	client := NewClientWithRunner(m)

	devs, err := client.ListDevices(context.Background())
	if err != nil {
		t.Fatalf("ListDevices failed: %v", err)
	}
	if len(devs) != 3 {
		t.Fatalf("expected 3 devices, got %d", len(devs))
	}
	if devs[0].Serial != "R3CN90ABCDE" || devs[0].Transport != "usb" {
		t.Fatalf("expected USB device first, got %+v", devs[0])
	}
	if devs[1].Serial != "192.168.2.170:37399" || devs[1].Transport != "wifi" {
		t.Fatalf("expected first Wi-Fi device second, got %+v", devs[1])
	}
	if devs[2].Serial != "adb-R3CN90ABCDE-xyz._adb-tls-connect._tcp" || devs[2].Transport != "wifi" {
		t.Fatalf("expected second Wi-Fi device third, got %+v", devs[2])
	}

	resolved, err := client.ResolveDevice(context.Background(), "")
	if err != nil {
		t.Fatalf("ResolveDevice should prefer single USB over Wi-Fi, got err: %v", err)
	}
	if resolved.Serial != "R3CN90ABCDE" || resolved.Transport != "usb" {
		t.Fatalf("expected USB device resolved, got %+v", resolved)
	}

	// 3. Two USB devices still return --serial ambiguity error.
	m.devicesOut = strings.Join([]string{
		"List of devices attached",
		"USB_A device model:Pixel_8 transport_id:1",
		"USB_B device model:Pixel_9 transport_id:2",
	}, "\n")
	if _, err := client.ResolveDevice(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "--serial") {
		t.Fatalf("expected --serial ambiguity error for 2 USB devices, got: %v", err)
	}

	// 4. Two Wi-Fi devices with 0 USB devices still return --serial ambiguity error.
	m.devicesOut = strings.Join([]string{
		"List of devices attached",
		"192.168.2.170:37399 device model:PGEM10 transport_id:3",
		"adb-R3CN90ABCDE-xyz._adb-tls-connect._tcp device model:PGEM10 transport_id:4",
	}, "\n")
	if _, err := client.ResolveDevice(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "--serial") {
		t.Fatalf("expected --serial ambiguity error for 2 Wi-Fi devices, got: %v", err)
	}
}

func TestBackupDeviceAbortsOnDisconnectAndRejectsTruncatedStream(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("adb-disc-salt-16"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	r, err := repo.Init(filepath.Join(tmp, "vault.shadowrepo"), "pw", &repo.InitOptions{
		Chunker:     chunker.Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768},
		MaxPackSize: 1024 * 1024,
		KDFParams:   &kdf,
	})
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	// 1. Truncated stream (size mismatch) is rejected and skipped when SkipErrors=true.
	m := &mockRunner{
		devicesOut: "List of devices attached\nUSB1\tdevice product:P model:M device:D\n",
		propsOut:   "[ro.serialno]: [HW1]\n[ro.product.model]: [M]\n",
		files: map[string]*virtualFile{
			"/sdcard/DCIM/good.jpg": {
				data:     []byte("valid-jpeg-bytes"),
				mtimeSec: 1000,
				mode:     "0644",
			},
			"/sdcard/DCIM/truncated.jpg": {
				data:         []byte("half"),
				reportedSize: 1024,
				mtimeSec:     2000,
				mode:         "0644",
			},
		},
	}
	client := NewClientWithRunner(m)
	res, err := BackupDevice(ctx, client, r, BackupOptions{
		RemoteRoot: "/sdcard",
		SkipErrors: true,
	})
	if err != nil {
		t.Fatalf("expected truncated file to be skipped with SkipErrors=true, got err: %v", err)
	}
	if res.SkippedFiles != 1 || len(res.Snapshot.Files) != 1 || res.Snapshot.Files[0].Path != "DCIM/good.jpg" {
		t.Fatalf("expected only good.jpg in snapshot and 1 skipped file, got skipped=%d files=%+v", res.SkippedFiles, res.Snapshot.Files)
	}
	if res.Snapshot.Incomplete {
		t.Fatalf("expected completed backup with skipped file to have Incomplete=false")
	}

	// Verify incremental backup immediately after skipped-file backup does NOT re-pull good.jpg.
	delete(m.files, "/sdcard/DCIM/truncated.jpg")
	prevStreams := m.streamCount
	completeRes, err := BackupDevice(ctx, client, r, BackupOptions{
		RemoteRoot: "/sdcard",
		SkipErrors: true,
	})
	if err != nil {
		t.Fatalf("clean baseline backup failed: %v", err)
	}
	if m.streamCount != prevStreams {
		t.Fatalf("expected 0 re-pulled files on incremental backup, got %d streams", m.streamCount-prevStreams)
	}
	if completeRes.Snapshot.Stats.UnchangedFiles != 1 || completeRes.Snapshot.Stats.ChangedFiles != 0 {
		t.Fatalf("expected 1 unchanged and 0 changed files, got %+v", completeRes.Snapshot.Stats)
	}

	// 2. Fatal ADB disconnect aborts the backup even when SkipErrors=true and records an interrupted snapshot.
	m.files["/sdcard/DCIM/disconnected.jpg"] = &virtualFile{
		data:     []byte("ignored"),
		mtimeSec: 3000,
		mode:     "0644",
		catErr:   errors.New("adb: device 'USB1' not found"),
	}
	if _, err := BackupDevice(ctx, client, r, BackupOptions{
		RemoteRoot: "/sdcard",
		SkipErrors: true,
	}); err == nil {
		t.Fatal("expected BackupDevice to abort on fatal ADB disconnect error even with SkipErrors=true")
	}
	snaps, err := r.ListSnapshots()
	if err != nil {
		t.Fatalf("ListSnapshots failed: %v", err)
	}
	if len(snaps) != 3 {
		t.Fatalf("expected 3 snapshots (1 skipped-incomplete, 1 complete, 1 interrupted), got %d snapshots", len(snaps))
	}
	var interrupted *repo.Snapshot
	for _, s := range snaps {
		if s.InterruptReason != "" {
			interrupted = s
			break
		}
	}
	if interrupted == nil || !interrupted.Incomplete {
		t.Fatalf("expected interrupted snapshot with Incomplete=true and InterruptReason, got %+v", snaps)
	}
	latestComplete, err := r.GetSnapshot("latest")
	if err != nil {
		t.Fatalf("GetSnapshot(latest) failed: %v", err)
	}
	if latestComplete.Incomplete || latestComplete.ID != completeRes.Snapshot.ID {
		t.Fatalf("expected GetSnapshot(latest) to return complete snapshot %s, got %+v", completeRes.Snapshot.ID, latestComplete)
	}
}

func TestBackupDeviceInheritsBaselinePersonalStructured(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("adb-inh-salt-16!"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	r, err := repo.Init(filepath.Join(tmp, "vault.shadowrepo"), "pw", &repo.InitOptions{
		Chunker:     chunker.Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768},
		MaxPackSize: 1024 * 1024,
		KDFParams:   &kdf,
	})
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	// Seed a baseline ADB snapshot containing personal structured data (contacts).
	streamRes, err := r.PutStream(strings.NewReader(`[{"id":"1","display_name":"Ada"}]`))
	if err != nil {
		t.Fatalf("PutStream failed: %v", err)
	}
	seedSnap := &repo.Snapshot{
		DeviceID: "HW1",
		Source:   "adb",
		Files:    nil,
		Structured: map[string]repo.BlobRef{
			"contacts": {
				Name:        "contacts",
				Size:        streamRes.TotalBytes,
				Chunks:      streamRes.Chunks,
				ContentHash: streamRes.ContentHash,
				UpdatedAt:   time.Now().UTC(),
			},
		},
	}
	if err := r.WriteSnapshot(seedSnap); err != nil {
		t.Fatalf("WriteSnapshot failed: %v", err)
	}

	m := &mockRunner{
		devicesOut: "List of devices attached\nUSB1\tdevice product:P model:M device:D\n",
		propsOut:   "[ro.serialno]: [HW1]\n[ro.product.model]: [M]\n",
		files: map[string]*virtualFile{
			"/sdcard/DCIM/photo.jpg": {
				data:     []byte("img"),
				mtimeSec: 1000,
				mode:     "0644",
			},
		},
	}
	client := NewClientWithRunner(m)
	res, err := BackupDevice(ctx, client, r, BackupOptions{
		RemoteRoot: "/sdcard",
		DeviceID:   "HW1",
	})
	if err != nil {
		t.Fatalf("BackupDevice failed: %v", err)
	}
	if _, ok := res.Snapshot.Structured["contacts"]; !ok {
		t.Fatalf("expected new ADB snapshot to inherit contacts from baseline, got %+v", res.Snapshot.Structured)
	}
}

func TestBackupDeviceReusesProtocolV1BaselineWithMillisMtime(t *testing.T) {
	r, err := repo.Init(filepath.Join(t.TempDir(), "vault.shadowrepo"), "pw", nil)
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	// Seed a prior protocol-v1 (wireless companion) snapshot whose DeviceID is the mTLS
	// slug ("oppo-pgem10") and whose MtimeNs has millisecond precision.
	photoBytes := []byte("already-synced-photo-bytes")
	putRes, err := r.PutStream(bytes.NewReader(photoBytes))
	if err != nil {
		t.Fatalf("PutStream failed: %v", err)
	}
	priorSnap := &repo.Snapshot{
		DeviceID:    "oppo-pgem10",
		DeviceModel: "OPPO PGEM10",
		Source:      "protocol-v1",
		CreatedAt:   time.Now().Add(-time.Hour).UTC(),
		Files: []repo.FileEntry{
			{
				Path:        "DCIM/Camera/IMG_001.jpg",
				Size:        int64(len(photoBytes)),
				MtimeNs:     1700000100456000000, // millisecond precision
				Mode:        "660",
				Chunks:      putRes.Chunks,
				ContentHash: putRes.ContentHash,
			},
		},
		Stats: repo.SnapshotStats{TotalFiles: 1, TotalBytes: int64(len(photoBytes))},
	}
	if err := r.WriteSnapshot(priorSnap); err != nil {
		t.Fatalf("WriteSnapshot failed: %v", err)
	}

	m := &mockRunner{
		devicesOut: "List of devices attached\n192.168.5.205:39821\tdevice product:PGEM10 model:PGEM10 device:OP528BL1\n",
		propsOut: strings.Join([]string{
			"OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "c8dd2c1c", "c8dd2c1c",
		}, "\n"+propSeparator+"\n"),
		files: map[string]*virtualFile{
			"/sdcard/DCIM/Camera/IMG_001.jpg": {
				data:     photoBytes,
				mtimeSec: 1700000100, // whole-second precision from ADB stat -c '%Y'
				mode:     "660",
			},
		},
	}
	client := NewClientWithRunner(m)
	res, err := BackupDevice(context.Background(), client, r, BackupOptions{
		RemoteRoot:   "/sdcard",
		AltDeviceIDs: []string{"oppo-pgem10"},
	})
	if err != nil {
		t.Fatalf("BackupDevice failed: %v", err)
	}
	if res.Snapshot.Stats.UnchangedFiles != 1 {
		t.Fatalf("expected 1 unchanged file reused from protocol-v1 baseline via AltDeviceIDs, got %+v", res.Snapshot.Stats)
	}

	// Verify that a newer protocol-v1 snapshot with matching hardware DeviceID ("c8dd2c1c")
	// takes precedence over an older ADB snapshot even without AltDeviceIDs, while a same-model
	// protocol-v1 snapshot from another phone ("oppo-pgem10-other") is never matched.
	r2, err := repo.Init(filepath.Join(t.TempDir(), "vault2.shadowrepo"), "pw", nil)
	if err != nil {
		t.Fatalf("repo.Init vault2 failed: %v", err)
	}
	defer r2.Close()
	putRes2, err := r2.PutStream(bytes.NewReader(photoBytes))
	if err != nil {
		t.Fatalf("PutStream vault2 failed: %v", err)
	}
	if err := r2.WriteSnapshot(&repo.Snapshot{
		DeviceID:    "c8dd2c1c",
		DeviceModel: "OPPO Find X6 Pro",
		Source:      "adb",
		CreatedAt:   time.Now().Add(-2 * time.Hour).UTC(),
	}); err != nil {
		t.Fatalf("WriteSnapshot older adb failed: %v", err)
	}
	// Another phone of the exact same model (different DeviceID) must NOT be used as baseline.
	if err := r2.WriteSnapshot(&repo.Snapshot{
		DeviceID:    "oppo-pgem10-other",
		DeviceModel: "OPPO PGEM10",
		Source:      "protocol-v1",
		CreatedAt:   time.Now().Add(-45 * time.Minute).UTC(),
		Files: []repo.FileEntry{
			{
				Path:        "DCIM/Camera/IMG_001.jpg",
				Size:        int64(len(photoBytes)),
				MtimeNs:     1700000100456000000,
				Mode:        "660",
				Chunks:      putRes2.Chunks,
				ContentHash: putRes2.ContentHash,
			},
		},
	}); err != nil {
		t.Fatalf("WriteSnapshot other-device protocol-v1 failed: %v", err)
	}
	m.mu.Lock()
	m.streamCount = 0
	m.mu.Unlock()
	resIsolated, err := BackupDevice(context.Background(), client, r2, BackupOptions{
		RemoteRoot: "/sdcard",
	})
	if err != nil {
		t.Fatalf("BackupDevice isolated failed: %v", err)
	}
	if resIsolated.Snapshot.Stats.UnchangedFiles != 0 || resIsolated.Snapshot.Stats.ChangedFiles != 1 {
		t.Fatalf("expected same-model snapshot from different DeviceID not to match baseline, got %+v", resIsolated.Snapshot.Stats)
	}

	// Hardware-bound protocol-v1 snapshot with matching DeviceID ("c8dd2c1c") IS matched without AltDeviceIDs.
	boundProto := &repo.Snapshot{
		DeviceID:    "c8dd2c1c",
		DeviceModel: "OPPO PGEM10",
		Source:      "protocol-v1",
		CreatedAt:   time.Now().Add(-10 * time.Minute).UTC(),
		Files: []repo.FileEntry{
			{
				Path:        "DCIM/Camera/IMG_001.jpg",
				Size:        int64(len(photoBytes)),
				MtimeNs:     1700000100456000000,
				Mode:        "660",
				Chunks:      putRes2.Chunks,
				ContentHash: putRes2.ContentHash,
			},
		},
	}
	if err := r2.WriteSnapshot(boundProto); err != nil {
		t.Fatalf("WriteSnapshot bound protocol-v1 failed: %v", err)
	}
	m.mu.Lock()
	m.streamCount = 0
	m.mu.Unlock()
	res2, err := BackupDevice(context.Background(), client, r2, BackupOptions{
		RemoteRoot: "/sdcard",
	})
	if err != nil {
		t.Fatalf("BackupDevice exact hardware DeviceID failed: %v", err)
	}
	if res2.Snapshot.Stats.UnchangedFiles != 1 || m.streamCount != 0 {
		t.Fatalf("expected 1 unchanged file and 0 streams for exact hardware DeviceID match, got stats=%+v streams=%d", res2.Snapshot.Stats, m.streamCount)
	}
}

func TestOpenRemoteFileFramingWatchdogAndNoOrphanChunks(t *testing.T) {
	ctx := context.Background()
	repoDir := filepath.Join(t.TempDir(), "vault.shadowrepo")
	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("adb-frame-salt16"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	r, err := repo.Init(repoDir, "pw", &repo.InitOptions{
		Chunker:     chunker.Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768},
		MaxPackSize: 1024 * 1024,
		KDFParams:   &kdf,
	})
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	// 1. Verify OpenRemoteFile preserves exact binary bytes (even if body starts with "__DS_ERR__:")
	//    and turns __DS_ERR__: into a non-fatal error without invoking PutStream.
	sizeCollidingErr := "Permission denied (size match)"
	m := &mockRunner{
		devicesOut: "List of devices attached\nUSB1\tdevice product:P model:M device:D\n",
		propsOut: strings.Join([]string{
			"OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "HW1", "HW1",
		}, "\n"+propSeparator+"\n"),
		files: map[string]*virtualFile{
			"/sdcard/Documents/tricky.txt": {
				data:     []byte("__DS_ERR__:literal body content\nsecond line\x00\x01"),
				mtimeSec: 1700000100,
				mode:     "644",
			},
			"/sdcard/Documents/zero_unreadable.bin": {
				data:         nil,
				reportedSize: 0,
				mtimeSec:     1700000101,
				mode:         "600",
				openErr:      "sh: can't open '/sdcard/Documents/zero_unreadable.bin': Permission denied",
			},
			"/sdcard/Documents/size_collide.bin": {
				data:         nil,
				reportedSize: int64(len(sizeCollidingErr)),
				mtimeSec:     1700000102,
				mode:         "600",
				openErr:      sizeCollidingErr,
			},
		},
	}
	client := NewClientWithRunner(m)

	rc, waitFn, err := client.OpenRemoteFile(ctx, "USB1", "/sdcard/Documents/tricky.txt")
	if err != nil {
		t.Fatalf("OpenRemoteFile tricky.txt failed: %v", err)
	}
	gotBody, err := io.ReadAll(rc)
	_ = rc.Close()
	_, waitErr := waitFn()
	if err != nil || waitErr != nil {
		t.Fatalf("read tricky.txt failed: read=%v wait=%v", err, waitErr)
	}
	if string(gotBody) != "__DS_ERR__:literal body content\nsecond line\x00\x01" {
		t.Fatalf("unexpected body bytes: %q", string(gotBody))
	}

	if _, _, err := client.OpenRemoteFile(ctx, "USB1", "/sdcard/Documents/zero_unreadable.bin"); err == nil || isFatalADBDisconnectErr(err) {
		t.Fatalf("expected non-fatal per-file error for __DS_ERR__, got: %v", err)
	}

	// Backup first with only valid tricky.txt so we establish baseline ChunkCount (including device_info).
	resBase, err := BackupDevice(ctx, client, r, BackupOptions{
		RemoteRoot: "/sdcard",
		SkipErrors: true,
		Excludes:   []string{"zero_unreadable.bin", "size_collide.bin"},
	})
	if err != nil {
		t.Fatalf("baseline backup failed: %v", err)
	}
	if len(resBase.Snapshot.Files) != 1 {
		t.Fatalf("expected 1 file in baseline, got %d", len(resBase.Snapshot.Files))
	}
	chunksBefore := r.ChunkCount()

	// Now run without excluding the 0-byte and size-colliding unreadable files.
	// Neither file may write any orphan chunk into the repo.
	res2, err := BackupDevice(ctx, client, r, BackupOptions{
		RemoteRoot: "/sdcard",
		SkipErrors: true,
	})
	if err != nil {
		t.Fatalf("backup with unreadable files failed: %v", err)
	}
	if res2.SkippedFiles != 2 {
		t.Fatalf("expected 2 skipped unreadable files, got %d (warnings=%v)", res2.SkippedFiles, res2.Warnings)
	}
	// Note: device_info JSON contains identical content, so its chunk is deduped and ChunkCount stays identical.
	if gotChunks := r.ChunkCount(); gotChunks != chunksBefore {
		t.Fatalf("expected repo.ChunkCount() unchanged at %d after __DS_ERR__ skips, got %d", chunksBefore, gotChunks)
	}

	// 2. Verify abrupt EOF before header triggers io.ErrUnexpectedEOF / fatal disconnect.
	m.streamHook = func(ctx context.Context, serial, remotePath string, call int) (io.ReadCloser, func() ([]byte, error), error, bool) {
		return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) {
			return []byte("adb: device offline"), errors.New("exit status 1")
		}, nil, true
	}
	_, _, err = client.OpenRemoteFile(ctx, "USB1", "/sdcard/Documents/tricky.txt")
	if err == nil || !errors.Is(err, io.ErrUnexpectedEOF) || !isFatalADBDisconnectErr(err) {
		t.Fatalf("expected fatal io.ErrUnexpectedEOF on abrupt EOF before header, got: %v", err)
	}

	// 3. Verify idleTimeoutReader aborts stalled streams promptly both before header and mid-body.
	m.streamHook = func(ctx context.Context, serial, remotePath string, call int) (io.ReadCloser, func() ([]byte, error), error, bool) {
		pr, pw := io.Pipe()
		if call%2 == 0 {
			// Mid-body hang: send header, then stall forever until closed.
			go func() {
				_, _ = pw.Write([]byte("__DS_OK__\npartial"))
			}()
		}
		return pr, func() ([]byte, error) {
			_ = pw.Close()
			return nil, nil
		}, nil, true
	}

	start := time.Now()
	if _, _, err := client.OpenRemoteFileWithTimeout(ctx, "USB1", "/sdcard/Documents/tricky.txt", 40*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded on header idle timeout, got: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("header idle timeout took too long: %s", elapsed)
	}

	rcMid, waitMid, err := client.OpenRemoteFileWithTimeout(ctx, "USB1", "/sdcard/Documents/tricky.txt", 40*time.Millisecond)
	if err != nil {
		t.Fatalf("unexpected error opening mid-body stall stream: %v", err)
	}
	startMid := time.Now()
	_, readMidErr := io.ReadAll(rcMid)
	_ = rcMid.Close()
	_, _ = waitMid()
	if !errors.Is(readMidErr, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded on mid-body idle timeout, got: %v", readMidErr)
	}
	if elapsed := time.Since(startMid); elapsed > 500*time.Millisecond {
		t.Fatalf("mid-body idle timeout took too long: %s", elapsed)
	}
}

func TestScanRemoteFilesPruneCommand(t *testing.T) {
	m := &mockRunner{
		files: map[string]*virtualFile{
			"/sdcard/DCIM/Camera/a.jpg": {data: []byte("jpg"), mtimeSec: 1700000100, mode: "660"},
		},
	}
	client := NewClientWithRunner(m)

	if _, _, err := client.ScanRemoteFiles(context.Background(), "SER1", "/sdcard", DefaultExcludes()); err != nil {
		t.Fatalf("ScanRemoteFiles failed: %v", err)
	}
	want := `find '/sdcard/.' \( -name '.thumbnails' -o -path '/sdcard/./DCIM/.thumbnails' -o -name '*.tmp' -o -name '.[Cc]ache' -o -name '[Cc]ache' \) -prune -o -type f -print0 | xargs -0 -n 100 stat -c '%s %Y %a %n'; rc=$?; printf '__DS_SCAN_EOF__:%d\n' "$rc"; exit "$rc"`
	if m.lastScanCmd != want {
		t.Fatalf("unexpected prune command:\n got: %s\nwant: %s", m.lastScanCmd, want)
	}

	// Root "/" scanTarget should be "/." and slash-trimmed patterns should work cleanly.
	if _, _, err := client.ScanRemoteFiles(context.Background(), "SER1", "/", []string{" /Android/data/ ", "  ", "///"}); err != nil {
		t.Fatalf("ScanRemoteFiles root failed: %v", err)
	}
	wantRoot := `find '/.' \( -path '/./Android/data' \) -prune -o -type f -print0 | xargs -0 -n 100 stat -c '%s %Y %a %n'; rc=$?; printf '__DS_SCAN_EOF__:%d\n' "$rc"; exit "$rc"`
	if m.lastScanCmd != wantRoot {
		t.Fatalf("unexpected root prune command:\n got: %s\nwant: %s", m.lastScanCmd, wantRoot)
	}

	// Empty-only excludes should omit -prune group entirely.
	if _, _, err := client.ScanRemoteFiles(context.Background(), "SER1", "/sdcard", []string{" ", "///"}); err != nil {
		t.Fatalf("ScanRemoteFiles empty excludes failed: %v", err)
	}
	wantNoExcludes := `find '/sdcard/.' -type f -print0 | xargs -0 -n 100 stat -c '%s %Y %a %n'; rc=$?; printf '__DS_SCAN_EOF__:%d\n' "$rc"; exit "$rc"`
	if m.lastScanCmd != wantNoExcludes {
		t.Fatalf("unexpected no-exclude command:\n got: %s\nwant: %s", m.lastScanCmd, wantNoExcludes)
	}
}

func TestScanRemoteFilesRejectsTruncatedAndSignalTerminatedStreams(t *testing.T) {
	ctx := context.Background()

	// 1. Mid-stream truncated stdout (missing __DS_SCAN_EOF__ marker) must fail with io.ErrUnexpectedEOF
	// even when valid stat lines and Permission denied stderr were emitted before truncation.
	mTrunc := &mockRunner{
		files: map[string]*virtualFile{
			"/sdcard/DCIM/Camera/a.jpg": {data: []byte("jpg"), mtimeSec: 1700000100, mode: "660"},
		},
		scanWarnings: "find: /sdcard/./Android/data: Permission denied\n",
		scanTruncate: true,
	}
	if _, _, err := NewClientWithRunner(mTrunc).ScanRemoteFiles(ctx, "SER1", "/sdcard", nil); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected truncated scan (err=nil) to fail with io.ErrUnexpectedEOF, got: %v", err)
	}
	mTrunc.scanErr = errors.New("exit status 1")
	if _, _, err := NewClientWithRunner(mTrunc).ScanRemoteFiles(ctx, "SER1", "/sdcard", nil); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected truncated scan (err=exit 1) to fail with io.ErrUnexpectedEOF, got: %v", err)
	}

	// 2. Fatal ADB disconnect error with non-empty stdout must fail immediately even if sentinel present.
	mDisc := &mockRunner{
		files: map[string]*virtualFile{
			"/sdcard/DCIM/Camera/a.jpg": {data: []byte("jpg"), mtimeSec: 1700000100, mode: "660"},
		},
		scanErr: errors.New("exit status 255"),
	}
	if _, _, err := NewClientWithRunner(mDisc).ScanRemoteFiles(ctx, "SER1", "/sdcard", nil); err == nil {
		t.Fatal("expected fatal ADB disconnect with non-empty stdout to fail")
	}

	// 3. Remote signal death (exit >= 128, e.g. SIGKILL=137) must fail with io.ErrUnexpectedEOF.
	mSig := &mockRunner{
		files: map[string]*virtualFile{
			"/sdcard/DCIM/Camera/a.jpg": {data: []byte("jpg"), mtimeSec: 1700000100, mode: "660"},
		},
		scanExitCode: 137,
	}
	if _, _, err := NewClientWithRunner(mSig).ScanRemoteFiles(ctx, "SER1", "/sdcard", nil); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected signal-killed scan (exit 137) to fail with io.ErrUnexpectedEOF, got: %v", err)
	}

	// 4. scanRemoteFilesWithRetry retries wireless scan automatically when first attempt is truncated.
	var attempts int
	retryRunner := &truncatedThenCompleteScanRunner{onAttempt: func(n int) { attempts = n }}
	serial := "adb-c8dd2c1c-sGLHjH._adb-tls-connect._tcp"
	files, _, err := scanRemoteFilesWithRetry(
		ctx,
		NewClientWithRunner(retryRunner),
		&serial,
		"c8dd2c1c",
		true,
		"/sdcard",
		nil,
		2,
		time.Millisecond,
		nil,
	)
	if err != nil {
		t.Fatalf("expected wireless scan retry after truncation to succeed, got: %v", err)
	}
	if attempts != 2 || len(files) != 2 {
		t.Fatalf("expected 2 attempts and 2 complete files, got attempts=%d files=%d", attempts, len(files))
	}
}

type truncatedThenCompleteScanRunner struct {
	scanCalls int
	onAttempt func(int)
}

func (r *truncatedThenCompleteScanRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) { return nil, nil }, nil
}

func (r *truncatedThenCompleteScanRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		cmd := strings.Join(args[3:], " ")
		if cmd == "echo ok" {
			return []byte("ok\n"), nil, nil
		}
		r.scanCalls++
		if r.onAttempt != nil {
			r.onAttempt(r.scanCalls)
		}
		if r.scanCalls == 1 {
			// Truncated output: 1 file emitted, NO __DS_SCAN_EOF__ sentinel.
			return []byte("12 1700000000 644 /sdcard/./a.txt\n"), []byte("find: /sdcard/./Android/data: Permission denied\n"), nil
		}
		return []byte("12 1700000000 644 /sdcard/./a.txt\n34 1700000001 644 /sdcard/./b.txt\n__DS_SCAN_EOF__:0\n"), nil, nil
	}
	return nil, nil, nil
}

func TestWirelessBackupDefaultConcurrencyAndRetryRecovery(t *testing.T) {
	ctx := context.Background()
	repoDir := filepath.Join(t.TempDir(), "vault.shadowrepo")
	r, err := repo.Init(repoDir, "pw", nil)
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	var (
		activeMu    sync.Mutex
		activeCount int
		maxActive   int
	)
	m := &mockRunner{
		devicesOut: "List of devices attached\n192.168.1.50:37891\tdevice product:PGEM10 model:PGEM10\n",
		propsOut: strings.Join([]string{
			"OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "HW_WIFI_1", "HW_WIFI_1",
		}, "\n"+propSeparator+"\n"),
		files: map[string]*virtualFile{
			"/sdcard/DCIM/1.jpg": {data: []byte("photo-1"), mtimeSec: 1700001000, mode: "660"},
			"/sdcard/DCIM/2.jpg": {data: []byte("photo-2"), mtimeSec: 1700001001, mode: "660"},
			"/sdcard/DCIM/3.jpg": {data: []byte("photo-3"), mtimeSec: 1700001002, mode: "660"},
		},
	}

	probeFailOnce := true
	m.probeHook = func(call int, serial string) error {
		if probeFailOnce {
			probeFailOnce = false
			return errors.New("adb: device offline")
		}
		return nil
	}
	m.connectHook = func(addr string) (string, error) {
		return "connected to " + addr, nil
	}

	failStreamCall := 2
	m.streamHook = func(ctx context.Context, serial, remotePath string, call int) (io.ReadCloser, func() ([]byte, error), error, bool) {
		activeMu.Lock()
		activeCount++
		if activeCount > maxActive {
			maxActive = activeCount
		}
		activeMu.Unlock()

		// Slight sleep so concurrent workers, if any existed, would overlap.
		time.Sleep(15 * time.Millisecond)

		dec := func() {
			activeMu.Lock()
			activeCount--
			activeMu.Unlock()
		}

		if call == failStreamCall {
			dec()
			return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) {
				return []byte("broken pipe"), errors.New("exit status 1")
			}, nil, true
		}

		m.mu.Lock()
		vf := m.files[remotePath]
		m.mu.Unlock()
		payload := append([]byte("__DS_OK__\n"), vf.data...)
		return io.NopCloser(bytes.NewReader(payload)), func() ([]byte, error) {
			dec()
			return nil, nil
		}, nil, true
	}

	client := NewClientWithRunner(m)
	res, err := BackupDevice(ctx, client, r, BackupOptions{
		RemoteRoot:     "/sdcard",
		RetryBaseDelay: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("wireless BackupDevice recovery failed: %v", err)
	}
	if maxActive != 1 {
		t.Fatalf("expected wireless default concurrency=1 (maxActive=1), got %d", maxActive)
	}
	if res.Snapshot.Incomplete || res.Snapshot.Stats.ChangedFiles != 3 {
		t.Fatalf("expected complete snapshot with 3 files after transient disconnect recovery, got %+v", res.Snapshot)
	}
	if len(m.connectCalls) != 1 || m.connectCalls[0] != "192.168.1.50:37891" {
		t.Fatalf("expected reconnect via adb connect 192.168.1.50:37891, got %v", m.connectCalls)
	}

	// Also verify mDNS wireless serial recovers via DiscoverMDNS + Connect.
	m2 := &mockRunner{
		devicesOut: "List of devices attached\nadb-HW_MDNS-xyz._adb-tls-connect._tcp\tdevice product:PGEM10 model:PGEM10\n",
		propsOut: strings.Join([]string{
			"OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "HW_MDNS", "HW_MDNS",
		}, "\n"+propSeparator+"\n"),
		mdnsOut: "List of discovered mdns services\nadb-HW_MDNS-xyz\t_adb-tls-connect._tcp.\t192.168.1.77:39999\n",
		files: map[string]*virtualFile{
			"/sdcard/DCIM/only.jpg": {data: []byte("mdns-photo"), mtimeSec: 1700002000, mode: "660"},
		},
	}
	mdnsProbeFail := true
	m2.probeHook = func(call int, serial string) error {
		if mdnsProbeFail {
			mdnsProbeFail = false
			return errors.New("device not found")
		}
		return nil
	}
	m2.connectHook = func(addr string) (string, error) {
		return "connected to " + addr, nil
	}
	m2.streamHook = func(ctx context.Context, serial, remotePath string, call int) (io.ReadCloser, func() ([]byte, error), error, bool) {
		if call == 1 {
			return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) {
				return []byte("transport error"), errors.New("exit status 1")
			}, nil, true
		}
		return nil, nil, nil, false
	}
	client2 := NewClientWithRunner(m2)
	resMDNS, err := BackupDevice(ctx, client2, r, BackupOptions{
		RemoteRoot:     "/sdcard",
		RetryBaseDelay: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("mDNS wireless BackupDevice recovery failed: %v", err)
	}
	if resMDNS.Snapshot.Stats.ChangedFiles != 1 || len(m2.connectCalls) != 1 || m2.connectCalls[0] != "192.168.1.77:39999" {
		t.Fatalf("unexpected mDNS reconnect behavior: snap=%+v connectCalls=%v", resMDNS.Snapshot, m2.connectCalls)
	}
}

func TestLayeredBaselineADBAndProtocolV1ExactMatchAndModelIsolation(t *testing.T) {
	ctx := context.Background()
	r, err := repo.Init(filepath.Join(t.TempDir(), "vault.shadowrepo"), "pw", nil)
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	put := func(s string) repo.StreamResult {
		res, putErr := r.PutStream(strings.NewReader(s))
		if putErr != nil {
			t.Fatalf("PutStream failed: %v", putErr)
		}
		return res
	}

	appState := put("app-state-bytes")
	obbData := put("game-obb-bytes")
	oldPhoto := put("photo-v1")
	newerPhoto := put("photo-v2")
	companionPhoto := put("companion-photo")
	calBlob := put(`[{"title":"Meeting"}]`)
	otherContactsBlob := put(`[{"name":"Stranger"}]`)

	// Older complete ADB snapshot for device X6SERIAL (has Android/data, Android/obb, and calendar).
	adbSnap := &repo.Snapshot{
		ID:          "20261121T080000Z-adb11111",
		DeviceID:    "X6SERIAL",
		DeviceModel: "OPPO Find X6 Pro",
		Source:      "adb",
		CreatedAt:   time.Now().Add(-3 * time.Hour).UTC(),
		Files: []repo.FileEntry{
			{Path: "Android/data/com.app/state.bin", Size: appState.TotalBytes, MtimeNs: 1700000100 * int64(time.Second), Mode: "660", Chunks: appState.Chunks, ContentHash: appState.ContentHash},
			{Path: "Android/obb/com.game/main.obb", Size: obbData.TotalBytes, MtimeNs: 1700000101 * int64(time.Second), Mode: "660", Chunks: obbData.Chunks, ContentHash: obbData.ContentHash},
			{Path: "DCIM/Camera/shared.jpg", Size: oldPhoto.TotalBytes, MtimeNs: 1700000102 * int64(time.Second), Mode: "660", Chunks: oldPhoto.Chunks, ContentHash: oldPhoto.ContentHash},
		},
		Structured: map[string]repo.BlobRef{
			"calendar": {Name: "calendar", Size: calBlob.TotalBytes, Chunks: calBlob.Chunks, ContentHash: calBlob.ContentHash, UpdatedAt: time.Now().UTC()},
		},
	}
	if err := r.WriteSnapshot(adbSnap); err != nil {
		t.Fatalf("WriteSnapshot adbSnap failed: %v", err)
	}

	// Same-model protocol-v1 snapshot from a DIFFERENT phone ("X6SERIAL_OTHER"):
	// must NEVER contaminate X6SERIAL's baseline or structured personal data.
	otherPhoneSnap := &repo.Snapshot{
		ID:          "20261121T083000Z-oth99999",
		DeviceID:    "X6SERIAL_OTHER",
		DeviceModel: "OPPO Find X6 Pro",
		Source:      "protocol-v1",
		CreatedAt:   time.Now().Add(-2 * time.Hour).UTC(),
		Files: []repo.FileEntry{
			{Path: "DCIM/Camera/shared.jpg", Size: newerPhoto.TotalBytes, MtimeNs: 1700000200456000000, Mode: "660", Chunks: newerPhoto.Chunks, ContentHash: newerPhoto.ContentHash},
			{Path: "DCIM/Camera/companion.jpg", Size: companionPhoto.TotalBytes, MtimeNs: 1700000201789000000, Mode: "660", Chunks: companionPhoto.Chunks, ContentHash: companionPhoto.ContentHash},
		},
		Structured: map[string]repo.BlobRef{
			"contacts": {Name: "contacts", Size: otherContactsBlob.TotalBytes, Chunks: otherContactsBlob.Chunks, ContentHash: otherContactsBlob.ContentHash, UpdatedAt: time.Now().UTC()},
		},
	}
	if err := r.WriteSnapshot(otherPhoneSnap); err != nil {
		t.Fatalf("WriteSnapshot otherPhoneSnap failed: %v", err)
	}

	m := &mockRunner{
		devicesOut: "List of devices attached\n192.168.1.90:40123\tdevice product:PGEM10 model:PGEM10\n",
		propsOut: strings.Join([]string{
			"OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "X6SERIAL", "X6SERIAL",
		}, "\n"+propSeparator+"\n"),
		files: map[string]*virtualFile{
			"/sdcard/Android/data/com.app/state.bin": {data: []byte("app-state-bytes"), mtimeSec: 1700000100, mode: "660"},
			"/sdcard/Android/obb/com.game/main.obb":  {data: []byte("game-obb-bytes"), mtimeSec: 1700000101, mode: "660"},
			"/sdcard/DCIM/Camera/shared.jpg":         {data: []byte("photo-v2"), mtimeSec: 1700000200, mode: "660"},
			"/sdcard/DCIM/Camera/companion.jpg":      {data: []byte("companion-photo"), mtimeSec: 1700000201, mode: "660"},
			"/sdcard/Documents/new_adb.txt":          {data: []byte("brand-new"), mtimeSec: 1700000300, mode: "644"},
		},
	}
	client := NewClientWithRunner(m)

	// 1. Without a matching protocol-v1 DeviceID, only X6SERIAL's own adbSnap is used (2 files reused, 3 streamed),
	// and otherPhoneSnap's contacts must NOT be inherited.
	resIsolated, err := BackupDevice(ctx, client, r, BackupOptions{
		RemoteRoot: "/sdcard",
	})
	if err != nil {
		t.Fatalf("BackupDevice isolated failed: %v", err)
	}
	if resIsolated.Snapshot.ParentID != adbSnap.ID {
		t.Fatalf("expected ParentID=%s (ignoring otherPhoneSnap), got %s", adbSnap.ID, resIsolated.Snapshot.ParentID)
	}
	if resIsolated.Snapshot.Stats.UnchangedFiles != 2 || resIsolated.Snapshot.Stats.ChangedFiles != 3 || m.streamCount != 3 {
		t.Fatalf("expected 2 unchanged and 3 streamed without model-only fallback, got stats=%+v streams=%d", resIsolated.Snapshot.Stats, m.streamCount)
	}
	if _, leaked := resIsolated.Snapshot.Structured["contacts"]; leaked {
		t.Fatalf("other same-model phone contacts leaked into X6SERIAL snapshot")
	}

	// 2. With a hardware-bound protocol-v1 snapshot matching X6SERIAL exactly, layered adb + protocol-v1
	// baseline merging reuses all 4 files (only 1 new file streamed) and inherits both calendar and contacts.
	rLayered, err := repo.Init(filepath.Join(t.TempDir(), "vault-layered.shadowrepo"), "pw", nil)
	if err != nil {
		t.Fatalf("repo.Init layered failed: %v", err)
	}
	defer rLayered.Close()

	putL := func(s string) repo.StreamResult {
		res, putErr := rLayered.PutStream(strings.NewReader(s))
		if putErr != nil {
			t.Fatalf("PutStream layered failed: %v", putErr)
		}
		return res
	}
	lApp := putL("app-state-bytes")
	lObb := putL("game-obb-bytes")
	lOld := putL("photo-v1")
	lNew := putL("photo-v2")
	lComp := putL("companion-photo")
	lCal := putL(`[{"title":"Meeting"}]`)
	lContacts := putL(`[{"name":"Ada"}]`)

	adbSnapL := &repo.Snapshot{
		ID:          "20261121T080000Z-adb11111",
		DeviceID:    "X6SERIAL",
		DeviceModel: "OPPO Find X6 Pro",
		Source:      "adb",
		CreatedAt:   time.Now().Add(-2 * time.Hour).UTC(),
		Files: []repo.FileEntry{
			{Path: "Android/data/com.app/state.bin", Size: lApp.TotalBytes, MtimeNs: 1700000100 * int64(time.Second), Mode: "660", Chunks: lApp.Chunks, ContentHash: lApp.ContentHash},
			{Path: "Android/obb/com.game/main.obb", Size: lObb.TotalBytes, MtimeNs: 1700000101 * int64(time.Second), Mode: "660", Chunks: lObb.Chunks, ContentHash: lObb.ContentHash},
			{Path: "DCIM/Camera/shared.jpg", Size: lOld.TotalBytes, MtimeNs: 1700000102 * int64(time.Second), Mode: "660", Chunks: lOld.Chunks, ContentHash: lOld.ContentHash},
		},
		Structured: map[string]repo.BlobRef{
			"calendar": {Name: "calendar", Size: lCal.TotalBytes, Chunks: lCal.Chunks, ContentHash: lCal.ContentHash, UpdatedAt: time.Now().UTC()},
		},
	}
	if err := rLayered.WriteSnapshot(adbSnapL); err != nil {
		t.Fatalf("WriteSnapshot adbSnapL failed: %v", err)
	}
	protoSnapL := &repo.Snapshot{
		ID:          "20261121T090000Z-prv22222",
		DeviceID:    "X6SERIAL",
		DeviceModel: "OPPO PGEM10",
		Source:      "protocol-v1",
		CreatedAt:   time.Now().Add(-1 * time.Hour).UTC(),
		Files: []repo.FileEntry{
			{Path: "DCIM/Camera/shared.jpg", Size: lNew.TotalBytes, MtimeNs: 1700000200456000000, Mode: "660", Chunks: lNew.Chunks, ContentHash: lNew.ContentHash},
			{Path: "DCIM/Camera/companion.jpg", Size: lComp.TotalBytes, MtimeNs: 1700000201789000000, Mode: "660", Chunks: lComp.Chunks, ContentHash: lComp.ContentHash},
		},
		Structured: map[string]repo.BlobRef{
			"contacts": {Name: "contacts", Size: lContacts.TotalBytes, Chunks: lContacts.Chunks, ContentHash: lContacts.ContentHash, UpdatedAt: time.Now().UTC()},
		},
	}
	if err := rLayered.WriteSnapshot(protoSnapL); err != nil {
		t.Fatalf("WriteSnapshot protoSnapL failed: %v", err)
	}

	m.mu.Lock()
	m.streamCount = 0
	m.mu.Unlock()
	res, err := BackupDevice(ctx, client, rLayered, BackupOptions{
		RemoteRoot: "/sdcard",
	})
	if err != nil {
		t.Fatalf("BackupDevice layered failed: %v", err)
	}
	if m.streamCount != 1 {
		t.Fatalf("expected only 1 new file streamed (4 reused across layered adb + protocol-v1), got %d streams", m.streamCount)
	}
	if res.Snapshot.ParentID != protoSnapL.ID {
		t.Fatalf("expected ParentID=%s, got %s", protoSnapL.ID, res.Snapshot.ParentID)
	}
	if res.Snapshot.Stats.UnchangedFiles != 4 || res.Snapshot.Stats.ChangedFiles != 1 {
		t.Fatalf("unexpected stats: %+v", res.Snapshot.Stats)
	}
	if _, ok := res.Snapshot.Structured["calendar"]; !ok {
		t.Fatalf("expected calendar inherited from baseADB")
	}
	if _, ok := res.Snapshot.Structured["contacts"]; !ok {
		t.Fatalf("expected contacts inherited from baseComplete protocol-v1")
	}
}

func TestWirelessHostPortGetDeviceInfoRetryAndFailCleanly(t *testing.T) {
	ctx := context.Background()
	r, err := repo.Init(filepath.Join(t.TempDir(), "vault.shadowrepo"), "pw", nil)
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	validProps := []byte(strings.Join([]string{
		"OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "X6_HW_SERIAL", "X6_HW_SERIAL",
	}, "\n"+propSeparator+"\n"))

	// 1. Fails first 2 GetDeviceInfo attempts, succeeds on 3rd -> uses HardwareSerial X6_HW_SERIAL.
	m := &mockRunner{
		devicesOut: "List of devices attached\n192.168.1.88:41234\tdevice product:PGEM10 model:PGEM10\n",
		files: map[string]*virtualFile{
			"/sdcard/Documents/a.txt": {data: []byte("hello"), mtimeSec: 1700000100, mode: "644"},
		},
		propsHook: func(call int) ([]byte, []byte, error) {
			if call <= 2 {
				return nil, []byte("device offline"), errors.New("exit status 1")
			}
			return validProps, nil, nil
		},
	}
	client := NewClientWithRunner(m)
	res, err := BackupDevice(ctx, client, r, BackupOptions{
		RemoteRoot:     "/sdcard",
		RetryBaseDelay: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("expected GetDeviceInfo retry to succeed, got: %v", err)
	}
	if m.propsCalls != 3 || res.Snapshot.DeviceID != "X6_HW_SERIAL" {
		t.Fatalf("expected 3 propsCalls and DeviceID=X6_HW_SERIAL, got calls=%d deviceID=%s", m.propsCalls, res.Snapshot.DeviceID)
	}

	// 2. Always fails GetDeviceInfo on host:port with empty opts.DeviceID -> returns error and creates no snapshot.
	mFail := &mockRunner{
		devicesOut: "List of devices attached\n192.168.1.88:41234\tdevice product:PGEM10 model:PGEM10\n",
		files: map[string]*virtualFile{
			"/sdcard/Documents/a.txt": {data: []byte("hello"), mtimeSec: 1700000100, mode: "644"},
		},
		propsHook: func(call int) ([]byte, []byte, error) {
			return nil, []byte("closed"), errors.New("exit status 1")
		},
	}
	snapsBefore, _ := r.ListSnapshots()
	if _, err := BackupDevice(ctx, NewClientWithRunner(mFail), r, BackupOptions{
		RemoteRoot:     "/sdcard",
		RetryBaseDelay: 5 * time.Millisecond,
	}); err == nil {
		t.Fatal("expected error when GetDeviceInfo persistently fails on host:port wireless serial without DeviceID")
	}
	if mFail.propsCalls != 3 {
		t.Fatalf("expected 1 initial + 2 retries = 3 GetDeviceInfo calls, got %d", mFail.propsCalls)
	}
	snapsAfter, _ := r.ListSnapshots()
	if len(snapsAfter) != len(snapsBefore) {
		t.Fatalf("expected no orphaned IP:port snapshot written on GetDeviceInfo failure")
	}
}

func TestOpenRemoteFileRawMkshPermissionDeniedSkippedCleanly(t *testing.T) {
	ctx := context.Background()
	r, err := repo.Init(filepath.Join(t.TempDir(), "vault.shadowrepo"), "pw", nil)
	if err != nil {
		t.Fatalf("repo.Init failed: %v", err)
	}
	defer r.Close()

	m := &mockRunner{
		devicesOut: "List of devices attached\nUSB1\tdevice product:P model:M\n",
		propsOut: strings.Join([]string{
			"OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "HW_MKSH", "HW_MKSH",
		}, "\n"+propSeparator+"\n"),
		files: map[string]*virtualFile{
			"/sdcard/Android/data/com.alltrails.alltrails/files/tiles/tiles.db-shm": {
				data:     []byte("ignored"),
				mtimeSec: 1700000100,
				mode:     "600",
			},
			"/sdcard/DCIM/good.jpg": {
				data:     []byte("good-bytes"),
				mtimeSec: 1700000101,
				mode:     "660",
			},
		},
		streamHook: func(ctx context.Context, serial, remotePath string, call int) (io.ReadCloser, func() ([]byte, error), error, bool) {
			if strings.HasSuffix(remotePath, "tiles.db-shm") {
				// Simulate raw mksh failure emitted without __DS_ERR__: prefix.
				rawErr := fmt.Sprintf("_: can't open %s: Permission denied\n", remotePath)
				return io.NopCloser(strings.NewReader(rawErr)), func() ([]byte, error) {
					return nil, errors.New("exit status 1")
				}, nil, true
			}
			return nil, nil, nil, false
		},
	}

	client := NewClientWithRunner(m)
	_, _, openErr := client.OpenRemoteFile(ctx, "USB1", "/sdcard/Android/data/com.alltrails.alltrails/files/tiles/tiles.db-shm")
	if openErr == nil {
		t.Fatal("expected error for raw mksh Permission denied")
	}
	if errors.Is(openErr, io.ErrUnexpectedEOF) {
		t.Fatalf("raw mksh Permission denied must not wrap io.ErrUnexpectedEOF: %v", openErr)
	}
	if isFatalADBDisconnectErr(openErr) {
		t.Fatalf("raw mksh Permission denied must not be treated as fatal ADB disconnect: %v", openErr)
	}

	res, err := BackupDevice(ctx, client, r, BackupOptions{
		RemoteRoot: "/sdcard",
		SkipErrors: true,
	})
	if err != nil {
		t.Fatalf("BackupDevice with SkipErrors=true should skip raw mksh Permission denied, got: %v", err)
	}
	if res.Snapshot.Incomplete || res.SkippedFiles != 1 || len(res.Snapshot.Files) != 1 || res.Snapshot.Files[0].Path != "DCIM/good.jpg" {
		t.Fatalf("unexpected backup result: res=%+v snap=%+v", res, res.Snapshot)
	}
}

func TestResolveADBBinaryInDir(t *testing.T) {
	adbName := "adb"
	if runtime.GOOS == "windows" {
		adbName = "adb.exe"
	}

	t.Run("empty dir returns empty", func(t *testing.T) {
		if got := resolveADBBinaryInDir(""); got != "" {
			t.Fatalf("expected empty string, got %q", got)
		}
	})

	t.Run("prefers sibling binary over bin and platform-tools", func(t *testing.T) {
		dir := t.TempDir()
		sibling := filepath.Join(dir, adbName)
		binPath := filepath.Join(dir, "bin", adbName)
		ptPath := filepath.Join(dir, "platform-tools", adbName)
		for _, p := range []string{sibling, binPath, ptPath} {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("stub"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if got := resolveADBBinaryInDir(dir); got != sibling {
			t.Fatalf("expected %q, got %q", sibling, got)
		}
	})

	t.Run("falls back to bin and platform-tools", func(t *testing.T) {
		dir := t.TempDir()
		ptPath := filepath.Join(dir, "platform-tools", adbName)
		if err := os.MkdirAll(filepath.Dir(ptPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ptPath, []byte("stub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := resolveADBBinaryInDir(dir); got != ptPath {
			t.Fatalf("expected %q, got %q", ptPath, got)
		}

		binPath := filepath.Join(dir, "bin", adbName)
		if err := os.MkdirAll(filepath.Dir(binPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(binPath, []byte("stub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := resolveADBBinaryInDir(dir); got != binPath {
			t.Fatalf("expected %q, got %q", binPath, got)
		}
	})

	if runtime.GOOS != "windows" {
		t.Run("skips non-executable file on unix", func(t *testing.T) {
			dir := t.TempDir()
			sibling := filepath.Join(dir, adbName)
			if err := os.WriteFile(sibling, []byte("not-exec"), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := resolveADBBinaryInDir(dir); got != "" {
				t.Fatalf("expected non-executable file to be skipped, got %q", got)
			}
		})
	}
}

type pullWatchdogRunner struct {
	mode string // "grow", "stall", "missing"
}

func (p *pullWatchdogRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) { return nil, nil }, nil
}

func (p *pullWatchdogRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 5 && args[0] == "-s" && args[2] == "pull" {
		localPath := args[4]
		switch p.mode {
		case "grow":
			for i := 0; i < 3; i++ {
				if err := os.WriteFile(localPath, bytes.Repeat([]byte("a"), (i+1)*16), 0o600); err != nil {
					return nil, nil, err
				}
				time.Sleep(25 * time.Millisecond)
			}
			return []byte("1 file pulled"), nil, nil
		case "stall":
			<-ctx.Done()
			return nil, nil, ctx.Err()
		case "missing":
			return nil, []byte("adb: error: remote object '/sdcard/missing.bin' does not exist"), errors.New("exit status 1")
		}
	}
	return nil, nil, nil
}

func TestPullRemoteFileWithTimeoutGrowthAndIdleWatchdog(t *testing.T) {
	// 1. Growing temp file stays alive past a short idleTimeout and cleans up on Close.
	cGrow := NewClientWithRunner(&pullWatchdogRunner{mode: "grow"})
	rc, waitFn, err := cGrow.PullRemoteFileWithTimeout(context.Background(), "192.168.5.205:39393", "/sdcard/grow.bin", 55*time.Millisecond)
	if err != nil {
		t.Fatalf("expected growing pull to succeed, got %v", err)
	}
	data, readErr := io.ReadAll(rc)
	closeErr := rc.Close()
	_, waitErr := waitFn()
	if readErr != nil || closeErr != nil || waitErr != nil {
		t.Fatalf("unexpected read/close/wait error: read=%v close=%v wait=%v", readErr, closeErr, waitErr)
	}
	if len(data) != 48 {
		t.Fatalf("expected 48 bytes, got %d", len(data))
	}

	// 2. Stalled pull triggers idle timeout and is treated as fatal disconnect.
	cStall := NewClientWithRunner(&pullWatchdogRunner{mode: "stall"})
	_, _, stallErr := cStall.PullRemoteFileWithTimeout(context.Background(), "192.168.5.205:39393", "/sdcard/stall.bin", 40*time.Millisecond)
	if !errors.Is(stallErr, context.DeadlineExceeded) || !isFatalADBDisconnectErr(stallErr) {
		t.Fatalf("expected DeadlineExceeded fatal disconnect error, got %v", stallErr)
	}

	// 3. Missing/permission-denied remote object is NOT treated as fatal disconnect.
	cMissing := NewClientWithRunner(&pullWatchdogRunner{mode: "missing"})
	_, _, missErr := cMissing.PullRemoteFileWithTimeout(context.Background(), "192.168.5.205:39393", "/sdcard/missing.bin", time.Second)
	if missErr == nil || isFatalADBDisconnectErr(missErr) {
		t.Fatalf("expected non-fatal per-file error, got %v", missErr)
	}
}

func TestEnsureWirelessTransportReadyPrefersHostPort(t *testing.T) {
	// 1. When mDNS serial disconnects and DiscoverMDNS yields host:port, prefer host:port.
	m := &mockRunner{
		mdnsOut:    "List of discovered mdns services\nadb-HW1-abc\t_adb-tls-connect._tcp.\t192.168.5.205:39393\n",
		connectOut: "connected to 192.168.5.205:39393",
		probeHook: func(_ int, serial string) error {
			if serial == "adb-HW1-abc._adb-tls-connect._tcp" {
				return errors.New("not found")
			}
			return nil
		},
	}
	got := ensureWirelessTransportReady(context.Background(), NewClientWithRunner(m), "adb-HW1-abc._adb-tls-connect._tcp", "HW1")
	if got != "192.168.5.205:39393" {
		t.Fatalf("expected host:port 192.168.5.205:39393, got %q", got)
	}

	// 2. When host:port fails because Android rotated the port, disconnect stale socket
	//    and fall through to DiscoverMDNS to switch to the new host:port.
	m2 := &mockRunner{
		mdnsOut:    "List of discovered mdns services\nadb-HW1-abc\t_adb-tls-connect._tcp.\t192.168.5.205:41111\n",
		connectOut: "connected to 192.168.5.205:41111",
		probeHook: func(_ int, serial string) error {
			if serial == "192.168.5.205:39393" {
				return errors.New("device offline")
			}
			return nil
		},
	}
	got2 := ensureWirelessTransportReady(context.Background(), NewClientWithRunner(m2), "192.168.5.205:39393", "HW1")
	if got2 != "192.168.5.205:41111" {
		t.Fatalf("expected rotated port 192.168.5.205:41111, got %q", got2)
	}
	if len(m2.disconnectCalls) == 0 || m2.disconnectCalls[0] != "192.168.5.205:39393" {
		t.Fatalf("expected stale host:port to be disconnected before reconnect, got %v", m2.disconnectCalls)
	}

	// 3. When host:port fails and DiscoverMDNS returns nothing, fall back to an online
	//    mDNS transport for the same hardware serial already listed in `adb devices`.
	m3 := &mockRunner{
		devicesOut: "List of devices attached\nadb-HW1-xyz._adb-tls-connect._tcp\tdevice product:PGEM10 model:PGEM10\n",
		mdnsOut:    "List of discovered mdns services\n",
		connectErr: errors.New("connection refused"),
		probeHook: func(_ int, serial string) error {
			if serial == "192.168.5.205:39393" {
				return errors.New("device offline")
			}
			return nil
		},
	}
	got3 := ensureWirelessTransportReady(context.Background(), NewClientWithRunner(m3), "192.168.5.205:39393", "HW1")
	if got3 != "adb-HW1-xyz._adb-tls-connect._tcp" {
		t.Fatalf("expected fallback to online mDNS serial, got %q", got3)
	}
}

func writeFakeADBScript(t *testing.T, logPath string) string {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "adb")
	script := fmt.Sprintf("#!/bin/sh\necho \"$*\" >> %q\nexit 0\n", logPath)
	if err := os.WriteFile(binPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake adb: %v", err)
	}
	return binPath
}

func TestExecRunnerKillOwnedServer(t *testing.T) {
	ctx := context.Background()

	// 1. Pre-existing server: must NOT kill-server on exit.
	log1 := filepath.Join(t.TempDir(), "adb1.log")
	r1 := &ExecRunner{
		ADBPath: writeFakeADBScript(t, log1),
		probeFn: func(string) bool { return true },
	}
	c1 := NewClientWithRunner(r1)
	if _, _, err := r1.Run(ctx, "devices"); err != nil {
		t.Fatalf("r1.Run devices: %v", err)
	}
	killed, err := c1.KillOwnedServer(ctx)
	if err != nil {
		t.Fatalf("c1.KillOwnedServer: %v", err)
	}
	if killed {
		t.Fatalf("expected pre-existing adb server not to be killed")
	}
	out1, _ := os.ReadFile(log1)
	if strings.Contains(string(out1), "kill-server") {
		t.Fatalf("unexpected kill-server invocation for pre-existing server: %s", string(out1))
	}

	// 2. Non-server command only (`version`): must NOT kill-server.
	log2 := filepath.Join(t.TempDir(), "adb2.log")
	r2 := &ExecRunner{
		ADBPath: writeFakeADBScript(t, log2),
		probeFn: func(string) bool { return false },
	}
	c2 := NewClientWithRunner(r2)
	if _, _, err := r2.Run(ctx, "version"); err != nil {
		t.Fatalf("r2.Run version: %v", err)
	}
	killed, err = c2.KillOwnedServer(ctx)
	if err != nil || killed {
		t.Fatalf("expected no kill after version-only command, got killed=%v err=%v", killed, err)
	}

	// 3. Owned server launched during run: must invoke kill-server once.
	log3 := filepath.Join(t.TempDir(), "adb3.log")
	listening := false
	r3 := &ExecRunner{
		ADBPath: writeFakeADBScript(t, log3),
		probeFn: func(string) bool { return listening },
	}
	c3 := NewClientWithRunner(r3)
	if _, _, err := r3.Run(ctx, "devices"); err != nil {
		t.Fatalf("r3.Run devices: %v", err)
	}
	listening = true // simulate adb daemon started by `adb devices`
	killed, err = c3.KillOwnedServer(ctx)
	if err != nil {
		t.Fatalf("c3.KillOwnedServer: %v", err)
	}
	if !killed {
		t.Fatalf("expected owned adb server to be killed")
	}
	out3, _ := os.ReadFile(log3)
	if !strings.Contains(string(out3), "kill-server") {
		t.Fatalf("expected kill-server in log, got: %s", string(out3))
	}

	// 4. Owned server already stopped externally before exit: skip kill-server.
	log4 := filepath.Join(t.TempDir(), "adb4.log")
	r4 := &ExecRunner{
		ADBPath: writeFakeADBScript(t, log4),
		probeFn: func(string) bool { return false },
	}
	c4 := NewClientWithRunner(r4)
	if _, _, err := r4.Run(ctx, "devices"); err != nil {
		t.Fatalf("r4.Run devices: %v", err)
	}
	killed, err = c4.KillOwnedServer(ctx)
	if err != nil || killed {
		t.Fatalf("expected skip when port no longer listening, got killed=%v err=%v", killed, err)
	}
	out4, _ := os.ReadFile(log4)
	if strings.Contains(string(out4), "kill-server") {
		t.Fatalf("unexpected kill-server when port not listening: %s", string(out4))
	}

	// 5. ANDROID_ADB_SERVER_PORT resolution.
	t.Setenv("ANDROID_ADB_SERVER_PORT", "5039")
	if got := adbServerAddress(); got != "127.0.0.1:5039" {
		t.Fatalf("expected 127.0.0.1:5039, got %q", got)
	}
	t.Setenv("ANDROID_ADB_SERVER_PORT", "invalid")
	if got := adbServerAddress(); got != "127.0.0.1:5037" {
		t.Fatalf("expected fallback 127.0.0.1:5037, got %q", got)
	}
}

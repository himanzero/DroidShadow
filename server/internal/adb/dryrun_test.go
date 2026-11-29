package adb

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"droidshadow/server/internal/repo"
)

type dryRunMockRunner struct {
	base    *mockRunner
	mu      sync.Mutex
	calls   [][]string
	dfOut   string
	removed []string
	touched []string
}

func (d *dryRunMockRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	d.mu.Lock()
	cp := append([]string(nil), args...)
	d.calls = append(d.calls, cp)
	d.mu.Unlock()

	rest := args
	if len(rest) >= 2 && rest[0] == "-s" {
		rest = rest[2:]
	}
	if len(rest) >= 2 && rest[0] == "shell" {
		cmdStr := strings.Join(rest[1:], " ")
		if strings.HasPrefix(cmdStr, "df -k ") {
			return []byte(d.dfOut), nil, nil
		}
		if strings.HasPrefix(cmdStr, "touch ") {
			target := unquoteShell(strings.TrimPrefix(cmdStr, "touch "))
			d.mu.Lock()
			d.touched = append(d.touched, target)
			d.mu.Unlock()
			d.base.mu.Lock()
			if d.base.files == nil {
				d.base.files = make(map[string]*virtualFile)
			}
			d.base.files[target] = &virtualFile{data: nil, mode: "660"}
			d.base.mu.Unlock()
			return nil, nil, nil
		}
		if strings.HasPrefix(cmdStr, "rm -rf ") {
			target := unquoteShell(strings.TrimPrefix(cmdStr, "rm -rf "))
			d.mu.Lock()
			d.removed = append(d.removed, target)
			d.mu.Unlock()
			d.base.mu.Lock()
			for p := range d.base.files {
				if p == target || strings.HasPrefix(p, target+"/") {
					delete(d.base.files, p)
				}
			}
			d.base.mu.Unlock()
			return nil, nil, nil
		}
	}
	return d.base.Run(ctx, args...)
}

func (d *dryRunMockRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return d.base.Stream(ctx, args...)
}

func TestValidateSandboxPath(t *testing.T) {
	bad := []string{
		"",
		"/sdcard",
		"/sdcard/DCIM",
		"/sdcard/DroidShadow_TestRestore",
		"/sdcard/DroidShadow_TestRestore/",
		"/sdcard/DroidShadow_TestRestore/../DCIM",
		"-rf",
	}
	for _, p := range bad {
		if _, err := ValidateSandboxPath(p); err == nil {
			t.Fatalf("expected ValidateSandboxPath(%q) to fail", p)
		}
	}

	got, err := ValidateSandboxPath("/sdcard/DroidShadow_TestRestore/snap123")
	if err != nil {
		t.Fatalf("expected valid sandbox path, got err: %v", err)
	}
	if got != "/sdcard/DroidShadow_TestRestore/snap123" {
		t.Fatalf("unexpected cleaned sandbox path: %q", got)
	}
}

func TestDryRunRestoreToDeviceReadOnly(t *testing.T) {
	root := t.TempDir()
	r, err := repo.Init(root, "pw", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "DCIM"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "DCIM", "a.jpg"), []byte("same-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "DCIM", "b.jpg"), []byte("new-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "DCIM", "c.jpg"), []byte("conflict-snap-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	snap, err := repo.BackupDir(r, src, "SER1", "")
	if err != nil {
		t.Fatal(err)
	}

	base := &mockRunner{
		devicesOut: "List of devices attached\nSER1\tdevice usb:1-1 model:Pixel\n",
		files: map[string]*virtualFile{
			"/sdcard/DCIM/a.jpg": {data: []byte("same-bytes"), mtimeSec: 1700000000},
			"/sdcard/DCIM/c.jpg": {data: []byte("different-remote-bytes"), mtimeSec: 1700000000},
		},
	}
	runner := &dryRunMockRunner{
		base:  base,
		dfOut: "Filesystem     1K-blocks    Used Available Use% Mounted on\n/dev/fuse       61000000 1000000  60000000   2% /storage/emulated\n",
	}
	client := NewClientWithRunner(runner)

	diff, err := DryRunRestoreToDevice(context.Background(), client, r, RestoreOptions{
		Serial:     "SER1",
		SnapshotID: snap.ID,
		RemoteRoot: "/sdcard",
		Conflict:   "skip",
	})
	if err != nil {
		t.Fatalf("DryRunRestoreToDevice: %v", err)
	}
	if diff.ToCreateFiles != 1 || diff.IdenticalFiles != 1 || diff.ConflictFiles != 1 || diff.WillSkipFiles != 1 || diff.WillOverwriteFiles != 0 {
		t.Fatalf("unexpected ADB diff: %+v", diff)
	}
	if diff.AvailableBytes != 60000000*1024 || diff.SpaceSufficient == nil || !*diff.SpaceSufficient {
		t.Fatalf("unexpected space metrics: %+v", diff)
	}

	// Ensure zero write commands (push, mkdir, touch, rm) occurred.
	for _, call := range runner.calls {
		joined := strings.Join(call, " ")
		if strings.Contains(joined, "push") || strings.Contains(joined, "mkdir") || strings.Contains(joined, "touch") || strings.Contains(joined, "rm -rf") {
			t.Fatalf("DryRunRestoreToDevice issued forbidden write command: %v", call)
		}
	}
}

func TestSandboxNoMediaAndCleanup(t *testing.T) {
	root := t.TempDir()
	r, err := repo.Init(root, "pw", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "photo.jpg"), []byte("jpg-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	snap, err := repo.BackupDir(r, src, "SER1", "")
	if err != nil {
		t.Fatal(err)
	}

	base := &mockRunner{
		devicesOut: "List of devices attached\nSER1\tdevice usb:1-1 model:Pixel\n",
		files:      map[string]*virtualFile{},
	}
	runner := &dryRunMockRunner{base: base}
	client := NewClientWithRunner(runner)

	sandboxDir := "/sdcard/DroidShadow_TestRestore/" + snap.ID
	res, err := RestoreToDevice(context.Background(), client, r, RestoreOptions{
		Serial:       "SER1",
		SnapshotID:   snap.ID,
		RemoteRoot:   sandboxDir,
		Conflict:     "overwrite",
		WriteNoMedia: true,
	})
	if err != nil {
		t.Fatalf("RestoreToDevice sandbox: %v", err)
	}
	if res.RestoredFiles != 1 {
		t.Fatalf("expected 1 restored file, got %+v", res)
	}
	if len(runner.touched) != 1 || runner.touched[0] != sandboxDir+"/.nomedia" {
		t.Fatalf("expected .nomedia touched at %s/.nomedia, got %v", sandboxDir, runner.touched)
	}

	// Cleanup rejects unsafe path without calling adb.
	if err := client.CleanupSandboxDir(context.Background(), "SER1", "/sdcard/DCIM"); err == nil {
		t.Fatalf("expected CleanupSandboxDir to reject /sdcard/DCIM")
	}
	if len(runner.removed) != 0 {
		t.Fatalf("expected no rm -rf calls on unsafe path")
	}

	// Cleanup succeeds on valid sandbox path.
	if err := client.CleanupSandboxDir(context.Background(), "SER1", sandboxDir); err != nil {
		t.Fatalf("CleanupSandboxDir valid: %v", err)
	}
	if len(runner.removed) != 1 || runner.removed[0] != sandboxDir {
		t.Fatalf("expected rm -rf %s, got %v", sandboxDir, runner.removed)
	}
}

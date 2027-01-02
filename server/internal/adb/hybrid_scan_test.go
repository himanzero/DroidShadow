package adb

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type hybridFuncRunner struct {
	runFn func(ctx context.Context, args ...string) ([]byte, []byte, error)
}

func (f *hybridFuncRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	return f.runFn(ctx, args...)
}

func (f *hybridFuncRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(strings.NewReader("")), func() ([]byte, error) { return nil, nil }, nil
}

func TestScanRemoteSubtreesSkipsAbsentAndNormalizesPaths(t *testing.T) {
	var cmds []string
	runner := &hybridFuncRunner{
		runFn: func(ctx context.Context, args ...string) ([]byte, []byte, error) {
			cmd := strings.Join(args, " ")
			cmds = append(cmds, cmd)
			if strings.Contains(cmd, "/sdcard/Android/data") {
				out := "120 1700000100 644 /sdcard/Android/data/./com.app/files/state.json\n" +
					"64 1700000100 644 /sdcard/Android/data/./com.app/cache/tmp.bin\n" +
					"__DS_SCAN_EOF__:1\n"
				return []byte(out), []byte("find: /sdcard/Android/data/./com.locked: Permission denied\n"), errors.New("exit status 1")
			}
			if strings.Contains(cmd, "/sdcard/Android/obb") {
				return []byte("__DS_SCAN_EOF__:0\n"), nil, nil
			}
			return nil, nil, errors.New("unexpected command: " + cmd)
		},
	}

	c := NewClientWithRunner(runner)
	files, warnings, err := c.ScanRemoteSubtrees(
		context.Background(),
		"192.168.1.50:40222",
		"/sdcard",
		[]string{"Android/data", "Android/obb"},
		[]string{"Android/data/com.app/cache"},
	)
	if err != nil {
		t.Fatalf("ScanRemoteSubtrees failed: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("expected 1 file after subtree exclude, got %+v", files)
	}
	if files[0].RelPath != "Android/data/com.app/files/state.json" {
		t.Fatalf("unexpected RelPath: %q", files[0].RelPath)
	}
	if files[0].RemotePath != "/sdcard/Android/data/com.app/files/state.json" {
		t.Fatalf("unexpected RemotePath: %q", files[0].RemotePath)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "Permission denied") {
		t.Fatalf("expected permission warning preserved, got %+v", warnings)
	}
	if len(cmds) != 2 || !strings.Contains(cmds[0], "-path '/sdcard/Android/data/./com.app/cache'") {
		t.Fatalf("expected subtree-relative find -path prune clause, got cmds=%v", cmds)
	}
}

func TestScanRemoteSubtreesToleratesEmptyPermissionDeniedAndFailsOnTruncation(t *testing.T) {
	// 1. Locked Android 14+ Android/data returning 0 files with exit status 1 and valid EOF sentinel
	// must succeed cleanly with warnings (never fail Phase B).
	lockedRunner := &hybridFuncRunner{
		runFn: func(ctx context.Context, args ...string) ([]byte, []byte, error) {
			return []byte("__DS_SCAN_EOF__:1\n"), []byte("find: /sdcard/Android/data/./com.pkg: Permission denied\n"), errors.New("exit status 1")
		},
	}
	cLocked := NewClientWithRunner(lockedRunner)
	files, warnings, err := cLocked.ScanRemoteSubtrees(context.Background(), "192.168.1.50:40222", "/sdcard", []string{"Android/data"}, nil)
	if err != nil {
		t.Fatalf("expected locked empty exit-1 subtree to succeed with warning, got err=%v", err)
	}
	if len(files) != 0 || len(warnings) == 0 {
		t.Fatalf("expected 0 files + permission warning, got files=%d warnings=%v", len(files), warnings)
	}

	// 2. Missing __DS_SCAN_EOF__ sentinel must still fail closed with io.ErrUnexpectedEOF.
	truncRunner := &hybridFuncRunner{
		runFn: func(ctx context.Context, args ...string) ([]byte, []byte, error) {
			return []byte("120 1700000100 644 /sdcard/Android/data/./com.app/file.bin\n"), nil, nil
		},
	}
	cTrunc := NewClientWithRunner(truncRunner)
	_, _, err = cTrunc.ScanRemoteSubtrees(context.Background(), "192.168.1.50:40222", "/sdcard", []string{"Android/data"}, nil)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected io.ErrUnexpectedEOF on truncated scoped scan, got %v", err)
	}
}

func TestTriggerCompanionHybridSyncCommandSafety(t *testing.T) {
	var captured []string
	runner := &hybridFuncRunner{
		runFn: func(ctx context.Context, args ...string) ([]byte, []byte, error) {
			captured = append([]string(nil), args...)
			return []byte("Starting: Intent { act=com.droidshadow.companion.ACTION_HYBRID_SYNC }"), nil, nil
		},
	}
	c := NewClientWithRunner(runner)
	if err := c.TriggerCompanionHybridSync(context.Background(), "192.168.1.50:40222", "0123456789abcdef0123456789abcdef", DeviceIdentity{
		HardwareDeviceID: "HW999",
		DeviceModel:      "OPPO Find X6 Pro",
	}); err != nil {
		t.Fatalf("TriggerCompanionHybridSync failed: %v", err)
	}
	joined := strings.Join(captured, " ")
	if !strings.Contains(joined, "ACTION_HYBRID_SYNC") {
		t.Fatalf("expected ACTION_HYBRID_SYNC in cmd: %s", joined)
	}
	if strings.Contains(joined, "auto_sync") || strings.Contains(joined, "server_port") || strings.Contains(joined, "token") {
		t.Fatalf("hybrid trigger must never pass auto_sync, server_port, or token: %s", joined)
	}
	if !strings.Contains(joined, "--es hybrid_session_id '0123456789abcdef0123456789abcdef'") {
		t.Fatalf("expected quoted hybrid_session_id in cmd: %s", joined)
	}

	// Reject unsafe session IDs.
	if err := c.TriggerCompanionHybridSync(context.Background(), "192.168.1.50:40222", "bad;rm -rf /", DeviceIdentity{}); err == nil {
		t.Fatalf("expected unsafe hybrid_session_id to be rejected")
	}
}

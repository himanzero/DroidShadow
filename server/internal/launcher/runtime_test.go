package launcher

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRuntimeInfoLifecycleAndDiscovery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	rtPath := filepath.Join(t.TempDir(), "runtime.json")
	if err := WriteRuntimeInfo(rtPath, RuntimeInfo{URL: srv.URL + "/", PID: 4242}); err != nil {
		t.Fatalf("WriteRuntimeInfo failed: %v", err)
	}

	info, err := ReadRuntimeInfo(rtPath)
	if err != nil {
		t.Fatalf("ReadRuntimeInfo failed: %v", err)
	}
	if info.PID != 4242 {
		t.Fatalf("expected pid 4242, got %d", info.PID)
	}

	found, err := DiscoverRunningServer("", rtPath, time.Second)
	if err != nil {
		t.Fatalf("DiscoverRunningServer failed: %v", err)
	}
	if found != srv.URL {
		t.Fatalf("expected %s, got %s", srv.URL, found)
	}

	// Clearing with mismatched PID must keep the file.
	ClearRuntimeInfo(rtPath, 9999)
	if _, err := os.Stat(rtPath); err != nil {
		t.Fatalf("expected runtime file to remain for mismatched PID: %v", err)
	}

	// Clearing with matching PID removes the file.
	ClearRuntimeInfo(rtPath, 4242)
	if _, err := os.Stat(rtPath); !os.IsNotExist(err) {
		t.Fatalf("expected runtime file to be removed, err=%v", err)
	}
}

func TestDiscoverRunningServerExplicit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" {
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	got, err := DiscoverRunningServer(srv.URL+"/", "", time.Second)
	if err != nil {
		t.Fatalf("DiscoverRunningServer explicit failed: %v", err)
	}
	if got != srv.URL {
		t.Fatalf("expected %s, got %s", srv.URL, got)
	}
}

func TestStableBinaryLinkAndEphemeralDetection(t *testing.T) {
	if !IsEphemeralExecutable("/var/folders/w_/abc/T/go-build12345/b001/exe/droidshadow") {
		t.Fatal("expected go-build path to be detected as ephemeral")
	}
	if IsEphemeralExecutable("/Applications/DroidShadow.app/Contents/MacOS/droidshadow-bin") {
		t.Fatal("expected /Applications binary to be treated as permanent")
	}

	// Simulate a permanent binary outside os.TempDir by using a local subdir or checking link behavior.
	// Note: t.TempDir() is under os.TempDir(), so test symlink creation explicitly with a fake non-temp path?
	// Instead, test with a permanent target in current working dir's temp test file? No, keep zero residue:
	// Verify ephemeral exe does NOT overwrite an existing valid stable symlink.
	dir := t.TempDir()
	stablePath := filepath.Join(dir, "bin", "droidshadow")
	if err := os.MkdirAll(filepath.Dir(stablePath), 0o700); err != nil {
		t.Fatal(err)
	}
	// Point stable link to /bin/sh (a real non-ephemeral executable on macOS/Linux).
	if _, err := os.Stat("/bin/sh"); err == nil {
		if err := os.Symlink("/bin/sh", stablePath); err != nil {
			t.Fatalf("symlink /bin/sh: %v", err)
		}
		got, eph, err := SyncStableBinaryLink("/var/folders/x/T/go-build999/b001/exe/droidshadow", stablePath)
		if err != nil {
			t.Fatalf("SyncStableBinaryLink failed: %v", err)
		}
		if !eph {
			t.Fatalf("expected ephemeral=true for go-build binary")
		}
		if got != stablePath {
			t.Fatalf("expected existing valid stable link %s to be preserved, got %s", stablePath, got)
		}

		// Syncing a real non-ephemeral binary updates the symlink atomically.
		got2, eph2, err := SyncStableBinaryLink("/bin/sh", stablePath)
		if err != nil {
			t.Fatalf("SyncStableBinaryLink permanent failed: %v", err)
		}
		if eph2 {
			t.Fatalf("expected ephemeral=false for /bin/sh")
		}
		if got2 != stablePath {
			t.Fatalf("expected stablePath %s, got %s", stablePath, got2)
		}

		// Removing the link cleans up both the symlink and the now-empty bin/ dir.
		RemoveStableBinaryLink(stablePath)
		if _, err := os.Lstat(stablePath); !os.IsNotExist(err) {
			t.Fatalf("expected stablePath to be removed, err=%v", err)
		}
		if _, err := os.Stat(filepath.Dir(stablePath)); !os.IsNotExist(err) {
			t.Fatalf("expected empty bin/ directory to be removed, err=%v", err)
		}
	}
}

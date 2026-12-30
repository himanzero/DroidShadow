package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"droidshadow/server/internal/adb"
)

type adbPrefsMockRunner struct {
	mu               sync.Mutex
	devicePrefsRaw   string
	deviceHasPrefs   bool
	pushedBroadcasts []string
	homescreenCalled bool
}

func (m *adbPrefsMockRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 1 && args[0] == "devices" {
		return []byte("List of devices attached\nUSB-PREFS-1\tdevice product:P model:M device:D\n"), nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		cmd := args[3]
		m.mu.Lock()
		defer m.mu.Unlock()
		switch {
		case strings.Contains(cmd, "adb_prefs.json") && strings.HasPrefix(cmd, "cat"):
			if !m.deviceHasPrefs {
				return nil, []byte("cat: /sdcard/Android/data/com.droidshadow.companion/files/adb_prefs.json: No such file or directory\n"), os.ErrNotExist
			}
			return []byte(m.devicePrefsRaw), nil, nil
		case strings.Contains(cmd, "ACTION_SYNC_ADB_PREFS"):
			m.pushedBroadcasts = append(m.pushedBroadcasts, cmd)
			return []byte("Broadcast completed: result=0\n"), nil, nil
		case strings.Contains(cmd, "excludes.json"):
			return nil, []byte("No such file or directory\n"), os.ErrNotExist
		case strings.Contains(cmd, "mWakefulness") || strings.Contains(cmd, "isStatusBarKeyguard") || strings.Contains(cmd, "wm size"):
			m.homescreenCalled = true
			// Report locked screen so CaptureHomescreen returns quickly with a warning without needing PNG encoding.
			return []byte("mWakefulness=Asleep\n"), nil, nil
		case strings.Contains(cmd, "getprop"):
			return []byte("ro.product.model=TestPhone\nro.build.version.release=14\n"), nil, nil
		case strings.Contains(cmd, "find "):
			return []byte("10\t1700000000\tDCIM/photo.jpg\n__DS_SCAN_EOF__:0\n"), nil, nil
		default:
			return []byte(""), nil, nil
		}
	}
	if len(args) >= 5 && args[0] == "-s" && args[2] == "pull" {
		if err := os.WriteFile(args[4], []byte("imgdata"), 0o600); err != nil {
			return nil, nil, err
		}
		return []byte("1 file pulled"), nil, nil
	}
	return nil, nil, nil
}

func (m *adbPrefsMockRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(strings.NewReader("__DS_OK__\nimgdata")), func() ([]byte, error) { return nil, nil }, nil
}

func TestHandleADBPrefsTwoWaySyncAndSSE(t *testing.T) {
	r := openTestRepo(t)
	runner := &adbPrefsMockRunner{}
	srv := NewServerWithOptions(
		r,
		"",
		WithDataDir(t.TempDir()),
		WithADBClient(adb.NewClientWithRunner(runner)),
	)
	defer srv.Close()

	ch, unsub := srv.hub.subscribe()
	defer unsub()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Initial GET when neither side has prefs.
	var got struct {
		Serial            string `json:"serial"`
		Exists            bool   `json:"exists"`
		CaptureHomescreen bool   `json:"capture_homescreen"`
		UpdatedAt         int64  `json:"updated_at"`
	}
	doJSONReq(t, ts.Client(), http.MethodGet, ts.URL+"/api/v1/adb/prefs", "", nil, http.StatusOK, &got)
	if got.Exists || got.CaptureHomescreen || got.UpdatedAt != 0 {
		t.Fatalf("expected empty initial prefs, got %+v", got)
	}

	// 2. PUT from PC/APK persists to server, pushes via ADB broadcast, and publishes SSE event.
	var putResp struct {
		OK                bool   `json:"ok"`
		PushedToDevice    bool   `json:"pushed_to_device"`
		CaptureHomescreen bool   `json:"capture_homescreen"`
		UpdatedAt         int64  `json:"updated_at"`
	}
	doJSONReq(t, ts.Client(), http.MethodPut, ts.URL+"/api/v1/adb/prefs", "", map[string]any{
		"capture_homescreen": true,
		"updated_at":         1000,
	}, http.StatusOK, &putResp)
	if !putResp.OK || !putResp.PushedToDevice || !putResp.CaptureHomescreen || putResp.UpdatedAt != 1000 {
		t.Fatalf("unexpected PUT response: %+v", putResp)
	}

	runner.mu.Lock()
	if len(runner.pushedBroadcasts) != 1 || !strings.Contains(runner.pushedBroadcasts[0], "--ez capture_homescreen true --el updated_at 1000") {
		t.Fatalf("expected ADB push broadcast, got %v", runner.pushedBroadcasts)
	}
	runner.mu.Unlock()

	select {
	case ev := <-ch:
		if ev.Name != "adb_prefs" {
			t.Fatalf("expected adb_prefs SSE event, got %q", ev.Name)
		}
		var evData map[string]any
		if err := json.Unmarshal(ev.Data, &evData); err != nil {
			t.Fatalf("unmarshal SSE event: %v", err)
		}
		if evData["capture_homescreen"] != true {
			t.Fatalf("expected SSE capture_homescreen=true, got %+v", evData)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for adb_prefs SSE event")
	}

	// 3. Simulate phone updating adb_prefs.json to newer timestamp (false @ 2000).
	runner.mu.Lock()
	runner.deviceHasPrefs = true
	runner.devicePrefsRaw = `{"capture_homescreen":false,"updated_at":2000}`
	runner.mu.Unlock()

	doJSONReq(t, ts.Client(), http.MethodGet, ts.URL+"/api/v1/adb/prefs", "", nil, http.StatusOK, &got)
	if !got.Exists || got.CaptureHomescreen || got.UpdatedAt != 2000 {
		t.Fatalf("expected newer device prefs to win, got %+v", got)
	}
	srvCfg, srvExists, err := srv.readServerPrefs()
	if err != nil || !srvExists || srvCfg.CaptureHomescreen || srvCfg.UpdatedAt != 2000 {
		t.Fatalf("expected server prefs to be updated from device, got %+v (exists=%v err=%v)", srvCfg, srvExists, err)
	}

	// 4. Server updated newer (true @ 3000) pushes back to older device on GET.
	if err := srv.writeServerPrefs(adb.CompanionPrefsConfig{
		CaptureHomescreen: true,
		UpdatedAt:         3000,
	}); err != nil {
		t.Fatalf("writeServerPrefs failed: %v", err)
	}
	doJSONReq(t, ts.Client(), http.MethodGet, ts.URL+"/api/v1/adb/prefs", "", nil, http.StatusOK, &got)
	if !got.Exists || !got.CaptureHomescreen || got.UpdatedAt != 3000 {
		t.Fatalf("expected newer server prefs to win, got %+v", got)
	}
	runner.mu.Lock()
	if len(runner.pushedBroadcasts) != 2 || !strings.Contains(runner.pushedBroadcasts[1], "--ez capture_homescreen true --el updated_at 3000") {
		t.Fatalf("expected second ADB push broadcast for newer server prefs, got %v", runner.pushedBroadcasts)
	}
	runner.mu.Unlock()
}

func TestHandleADBBackupPrefsFallbackAndExplicitOverride(t *testing.T) {
	runBackup := func(t *testing.T, body map[string]any, expectHomescreen bool) {
		t.Helper()
		r := openTestRepo(t)
		runner := &adbPrefsMockRunner{}
		srv := NewServerWithOptions(
			r,
			"",
			WithDataDir(t.TempDir()),
			WithADBClient(adb.NewClientWithRunner(runner)),
		)
		defer srv.Close()

		if err := srv.writeServerPrefs(adb.CompanionPrefsConfig{
			CaptureHomescreen: true,
			UpdatedAt:         5000,
		}); err != nil {
			t.Fatalf("writeServerPrefs failed: %v", err)
		}

		ts := httptest.NewServer(srv.Handler())
		defer ts.Close()

		var job ADBBackupState
		doJSONReq(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/adb/backup", "", body, http.StatusAccepted, &job)

		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			doJSONReq(t, ts.Client(), http.MethodGet, ts.URL+"/api/v1/adb/backup/status", "", nil, http.StatusOK, &job)
			if job.State == "succeeded" || job.State == "failed" {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if job.State != "succeeded" {
			t.Fatalf("expected backup to succeed, got %+v", job)
		}

		runner.mu.Lock()
		called := runner.homescreenCalled
		runner.mu.Unlock()
		if called != expectHomescreen {
			t.Fatalf("expected homescreenCalled=%v, got %v", expectHomescreen, called)
		}
	}

	t.Run("omitted capture_homescreen falls back to server prefs", func(t *testing.T) {
		runBackup(t, map[string]any{
			"include_companion": false,
			"include_apps":      false,
		}, true)
	})

	t.Run("explicit capture_homescreen false overrides server prefs", func(t *testing.T) {
		runBackup(t, map[string]any{
			"include_companion":  false,
			"include_apps":       false,
			"capture_homescreen": false,
		}, false)
	})
}

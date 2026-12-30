package adb

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func makeTestPNG(w, h int, statusColor, bodyColor color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	statusH := h * 5 / 100
	if statusH == 0 && h > 1 {
		statusH = 1
	}
	for y := 0; y < h; y++ {
		c := bodyColor
		if y < statusH {
			c = statusColor
		}
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

type mockHomescreenRunner struct {
	powerOut     string
	windowOut    string
	wmSizeOut    string
	currentPage  string // "minus_one", "home", "page_2", "page_3"
	hasMinusOne  bool
	pages        map[string][]byte
	statusToggle bool
	tempFiles    map[string][]byte
	execOutCalls int
	pullCalls    int
	rmCalls      int
}

func (m *mockHomescreenRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) { return nil, nil }, nil
}

func (m *mockHomescreenRunner) currentPNG() []byte {
	if m.statusToggle && m.currentPage == "home" {
		// Flip status bar color on subsequent captures of "home" to ensure status bar is ignored.
		m.statusToggle = false
		return makeTestPNG(20, 40, color.RGBA{255, 0, 0, 255}, color.RGBA{10, 20, 30, 255})
	}
	return m.pages[m.currentPage]
}

func (m *mockHomescreenRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 3 && args[0] == "-s" && args[2] == "shell" {
		cmd := strings.Join(args[3:], " ")
		switch {
		case cmd == screenStateCombinedCmd:
			return []byte(m.powerOut + "\n" + screenStateWinSeparator + "\n" + m.windowOut + "\n"), nil, nil
		case cmd == screenStateFallbackCmd:
			return []byte(m.windowOut + "\n"), nil, nil
		case cmd == "dumpsys power":
			return []byte(m.powerOut), nil, nil
		case cmd == "dumpsys window policy":
			return []byte(m.windowOut), nil, nil
		case cmd == "wm size":
			return []byte(m.wmSizeOut), nil, nil
		case cmd == "input keyevent KEYCODE_HOME":
			m.currentPage = "home"
			return nil, nil, nil
		case strings.HasPrefix(cmd, "screencap -p "):
			remotePath := strings.TrimSpace(strings.TrimPrefix(cmd, "screencap -p "))
			if m.tempFiles == nil {
				m.tempFiles = make(map[string][]byte)
			}
			m.tempFiles[remotePath] = m.currentPNG()
			return nil, nil, nil
		case strings.HasPrefix(cmd, "rm -f "):
			remotePath := strings.TrimSpace(strings.TrimPrefix(cmd, "rm -f "))
			m.rmCalls++
			delete(m.tempFiles, remotePath)
			return nil, nil, nil
		case strings.HasPrefix(cmd, "input swipe "):
			parts := strings.Fields(cmd)
			x1, _ := strconv.Atoi(parts[2])
			x2, _ := strconv.Atoi(parts[4])
			// Swipe left-to-right (x1 < x2) goes left (towards minus_one)
			if x1 < x2 {
				if m.currentPage == "home" && m.hasMinusOne {
					m.currentPage = "minus_one"
				}
			} else {
				// Swipe right-to-left (x1 > x2) goes right
				switch m.currentPage {
				case "minus_one":
					m.currentPage = "home"
				case "home":
					if _, ok := m.pages["page_2"]; ok {
						m.currentPage = "page_2"
					}
				case "page_2":
					if _, ok := m.pages["page_3"]; ok {
						m.currentPage = "page_3"
					}
				}
			}
			return nil, nil, nil
		}
	}
	if len(args) >= 5 && args[0] == "-s" && args[2] == "pull" {
		m.pullCalls++
		remotePath := args[3]
		localPath := args[4]
		data, ok := m.tempFiles[remotePath]
		if !ok {
			return nil, []byte("remote object does not exist"), errors.New("exit status 1")
		}
		if err := os.WriteFile(localPath, data, 0o600); err != nil {
			return nil, nil, err
		}
		return nil, nil, nil
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "exec-out" && args[3] == "screencap" {
		m.execOutCalls++
		return m.currentPNG(), nil, nil
	}
	return nil, nil, nil
}

func TestCaptureHomescreenLocked(t *testing.T) {
	prevDelay := homescreenSettleDelay
	homescreenSettleDelay = 0
	defer func() { homescreenSettleDelay = prevDelay }()

	runner := &mockHomescreenRunner{
		powerOut:  "mWakefulness=Awake",
		windowOut: "mShowingLockscreen=true",
	}
	client := NewClientWithRunner(runner)
	_, err := CaptureHomescreen(context.Background(), client, "SER1", nil)
	if err != ErrScreenLocked {
		t.Fatalf("expected ErrScreenLocked, got %v", err)
	}

	// ColorOS / Android 14+ KeyguardServiceDelegate format when display is awake on lockscreen.
	runner2 := &mockHomescreenRunner{
		powerOut:  "mWakefulness=Awake",
		windowOut: "KeyguardServiceDelegate\n  showing=true\n  KeyguardStateMonitor\n    mIsShowing=true",
	}
	client2 := NewClientWithRunner(runner2)
	_, err2 := CaptureHomescreen(context.Background(), client2, "SER1", nil)
	if err2 != ErrScreenLocked {
		t.Fatalf("expected ErrScreenLocked for KeyguardServiceDelegate, got %v", err2)
	}
}

func TestCaptureHomescreenWithMinusOneAndStatusBarIgnore(t *testing.T) {
	prevDelay := homescreenSettleDelay
	homescreenSettleDelay = 0
	defer func() { homescreenSettleDelay = prevDelay }()

	runner := &mockHomescreenRunner{
		powerOut:     "mWakefulness=Awake",
		windowOut:    "mShowingLockscreen=false",
		wmSizeOut:    "Physical size: 1080x2400\n",
		hasMinusOne:  true,
		statusToggle: true,
		pages: map[string][]byte{
			"minus_one": makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{50, 50, 50, 255}),
			"home":      makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{10, 20, 30, 255}),
			"page_2":    makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{40, 80, 120, 255}),
			"page_3":    makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{90, 10, 150, 255}),
		},
	}
	client := NewClientWithRunner(runner)
	pages, err := CaptureHomescreen(context.Background(), client, "SER1", nil)
	if err != nil {
		t.Fatalf("CaptureHomescreen failed: %v", err)
	}
	if len(pages) != 4 {
		t.Fatalf("expected 4 pages (minus_one, home, page_2, page_3), got %d", len(pages))
	}
	wantLabels := []string{"minus_one", "home", "page_2", "page_3"}
	for i, want := range wantLabels {
		if pages[i].Label != want {
			t.Fatalf("page[%d].Label = %q, want %q", i, pages[i].Label, want)
		}
	}
}

func TestCaptureHomescreenNoMinusOneStatusBarChangeStop(t *testing.T) {
	prevDelay := homescreenSettleDelay
	homescreenSettleDelay = 0
	defer func() { homescreenSettleDelay = prevDelay }()

	runner := &mockHomescreenRunner{
		powerOut:     "mWakefulness=Awake",
		windowOut:    "mShowingLockscreen=false",
		wmSizeOut:    "Physical size: 1080x2400\n",
		hasMinusOne:  false,
		statusToggle: true,
		pages: map[string][]byte{
			"home": makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{10, 20, 30, 255}),
		},
	}
	client := NewClientWithRunner(runner)
	pages, err := CaptureHomescreen(context.Background(), client, "SER1", nil)
	if err != nil {
		t.Fatalf("CaptureHomescreen failed: %v", err)
	}
	if len(pages) != 1 || pages[0].Label != "home" {
		t.Fatalf("expected only [home], got %+v", pages)
	}
}

type stalledScreencapRunner struct {
	mockHomescreenRunner
}

func (s *stalledScreencapRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 4 && args[0] == "-s" && ((args[2] == "exec-out" && args[3] == "screencap") || (args[2] == "shell" && args[3] == "screencap")) {
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}
	return s.mockHomescreenRunner.Run(ctx, args...)
}

func TestCaptureScreenshotWirelessUsesTempFileAndPull(t *testing.T) {
	wantPNG := makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{10, 20, 30, 255})
	runner := &mockHomescreenRunner{
		currentPage: "home",
		pages:       map[string][]byte{"home": wantPNG},
	}
	client := NewClientWithRunner(runner)

	got, err := client.CaptureScreenshot(context.Background(), "adb-c8dd2c1c-sGLHjH._adb-tls-connect._tcp")
	if err != nil {
		t.Fatalf("CaptureScreenshot wireless failed: %v", err)
	}
	if !bytes.Equal(got, wantPNG) {
		t.Fatalf("pulled PNG mismatch: got %d bytes, want %d bytes", len(got), len(wantPNG))
	}
	if runner.execOutCalls != 0 {
		t.Fatalf("expected 0 exec-out calls for wireless serial, got %d", runner.execOutCalls)
	}
	if runner.pullCalls != 1 || runner.rmCalls != 1 {
		t.Fatalf("expected 1 pull and 1 rm cleanup call, got pull=%d rm=%d", runner.pullCalls, runner.rmCalls)
	}
	if len(runner.tempFiles) != 0 {
		t.Fatalf("expected remote temp file to be cleaned up, remaining: %v", runner.tempFiles)
	}
}

func TestCaptureHomescreenCommandTimeout(t *testing.T) {
	prevDelay := homescreenSettleDelay
	prevCmdTimeout := homescreenCommandTimeout
	prevShotTimeout := homescreenScreenshotTimeout
	prevRetryDelay := homescreenRetryDelay
	prevMaxRetries := homescreenMaxPageRetries
	homescreenSettleDelay = 0
	homescreenCommandTimeout = 30 * time.Millisecond
	homescreenScreenshotTimeout = 30 * time.Millisecond
	homescreenRetryDelay = 0
	homescreenMaxPageRetries = 0
	defer func() {
		homescreenSettleDelay = prevDelay
		homescreenCommandTimeout = prevCmdTimeout
		homescreenScreenshotTimeout = prevShotTimeout
		homescreenRetryDelay = prevRetryDelay
		homescreenMaxPageRetries = prevMaxRetries
	}()

	runner := &stalledScreencapRunner{
		mockHomescreenRunner: mockHomescreenRunner{
			powerOut:  "mWakefulness=Awake",
			windowOut: "mShowingLockscreen=false",
			wmSizeOut: "Physical size: 1080x2400\n",
		},
	}
	client := NewClientWithRunner(runner)
	parentCtx := context.Background()
	_, err := CaptureHomescreen(parentCtx, client, "SER1", nil)
	if err == nil {
		t.Fatal("expected timeout error when screencap stalls, got nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded error, got %v", err)
	}
	if parentCtx.Err() != nil {
		t.Fatalf("expected parent context to remain active, got %v", parentCtx.Err())
	}
}

type flakyPageRunner struct {
	mockHomescreenRunner
	failPage      string
	remainingFail int
}

func (f *flakyPageRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 4 && args[0] == "-s" && args[2] == "exec-out" && args[3] == "screencap" {
		if f.currentPage == f.failPage && f.remainingFail > 0 {
			f.remainingFail--
			return nil, nil, errors.New("exit status 255")
		}
	}
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" && args[3] == "screencap" {
		if f.currentPage == f.failPage && f.remainingFail > 0 {
			f.remainingFail--
			return nil, nil, errors.New("exit status 255")
		}
	}
	return f.mockHomescreenRunner.Run(ctx, args...)
}

func TestCaptureHomescreenRetriesTransientPageError(t *testing.T) {
	prevDelay := homescreenSettleDelay
	prevRetryDelay := homescreenRetryDelay
	prevMaxRetries := homescreenMaxPageRetries
	homescreenSettleDelay = 0
	homescreenRetryDelay = 0
	homescreenMaxPageRetries = 1
	defer func() {
		homescreenSettleDelay = prevDelay
		homescreenRetryDelay = prevRetryDelay
		homescreenMaxPageRetries = prevMaxRetries
	}()

	runner := &flakyPageRunner{
		mockHomescreenRunner: mockHomescreenRunner{
			powerOut:  "mWakefulness=Awake",
			windowOut: "mShowingLockscreen=false",
			wmSizeOut: "Physical size: 1080x2400\n",
			pages: map[string][]byte{
				"home":   makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{10, 20, 30, 255}),
				"page_2": makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{40, 80, 120, 255}),
			},
		},
		failPage:      "page_2",
		remainingFail: 1,
	}
	client := NewClientWithRunner(runner)
	pages, err := CaptureHomescreen(context.Background(), client, "SER1", nil)
	if err != nil {
		t.Fatalf("expected transient error on page_2 to recover via retry, got %v", err)
	}
	if len(pages) != 2 || pages[0].Label != "home" || pages[1].Label != "page_2" {
		t.Fatalf("expected [home page_2], got %+v", pages)
	}
}

func TestCaptureHomescreenPreservesPartialPagesOnDisconnect(t *testing.T) {
	prevDelay := homescreenSettleDelay
	prevRetryDelay := homescreenRetryDelay
	prevMaxRetries := homescreenMaxPageRetries
	homescreenSettleDelay = 0
	homescreenRetryDelay = 0
	homescreenMaxPageRetries = 1
	defer func() {
		homescreenSettleDelay = prevDelay
		homescreenRetryDelay = prevRetryDelay
		homescreenMaxPageRetries = prevMaxRetries
	}()

	runner := &flakyPageRunner{
		mockHomescreenRunner: mockHomescreenRunner{
			powerOut:  "mWakefulness=Awake",
			windowOut: "mShowingLockscreen=false",
			wmSizeOut: "Physical size: 1080x2400\n",
			pages: map[string][]byte{
				"home":   makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{10, 20, 30, 255}),
				"page_2": makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{40, 80, 120, 255}),
				"page_3": makeTestPNG(20, 40, color.RGBA{0, 0, 0, 255}, color.RGBA{90, 10, 150, 255}),
			},
		},
		failPage:      "page_3",
		remainingFail: 10,
	}
	client := NewClientWithRunner(runner)
	pages, err := CaptureHomescreen(context.Background(), client, "SER1", nil)
	if err == nil {
		t.Fatal("expected error when page_3 persistently disconnects")
	}
	if len(pages) != 2 || pages[0].Label != "home" || pages[1].Label != "page_2" {
		t.Fatalf("expected partial pages [home page_2] to be preserved, got %d pages", len(pages))
	}
}

type flakyScanRunner struct {
	scanAttempts int
}

func (f *flakyScanRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) { return nil, nil }, nil
}

func (f *flakyScanRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 4 && args[0] == "-s" && args[2] == "shell" {
		cmd := strings.Join(args[3:], " ")
		if cmd == "echo ok" {
			return []byte("ok\n"), nil, nil
		}
		f.scanAttempts++
		if f.scanAttempts == 1 {
			return nil, []byte("adb: device 'adb-c8dd2c1c-sGLHjH._adb-tls-connect._tcp' not found"), errors.New("exit status 1")
		}
		return []byte("12 1700000000 644 /sdcard/./note.txt\n__DS_SCAN_EOF__:0\n"), nil, nil
	}
	return nil, nil, nil
}

func TestScanRemoteFilesWithRetryWireless(t *testing.T) {
	runner := &flakyScanRunner{}
	client := NewClientWithRunner(runner)
	serial := "adb-c8dd2c1c-sGLHjH._adb-tls-connect._tcp"

	var retryEvents []RetryState
	files, _, err := scanRemoteFilesWithRetry(
		context.Background(),
		client,
		&serial,
		"c8dd2c1c",
		true,
		"/sdcard",
		nil,
		2,
		time.Millisecond,
		func(rs RetryState) {
			retryEvents = append(retryEvents, rs)
		},
	)
	if err != nil {
		t.Fatalf("expected wireless scan retry to succeed, got %v", err)
	}
	if len(retryEvents) != 2 || retryEvents[0].Attempt != 1 || retryEvents[0].MaxAttempts != 2 || retryEvents[0].NextRetryAt == nil || !retryEvents[1].Probing {
		t.Fatalf("expected backoff + probing retry telemetry, got %+v", retryEvents)
	}
	if runner.scanAttempts != 2 {
		t.Fatalf("expected 2 scan attempts, got %d", runner.scanAttempts)
	}
	if len(files) != 1 || files[0].RelPath != "note.txt" {
		t.Fatalf("unexpected scanned files: %+v", files)
	}
}

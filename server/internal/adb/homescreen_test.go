package adb

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"strconv"
	"strings"
	"testing"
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
}

func (m *mockHomescreenRunner) Stream(_ context.Context, _ ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(bytes.NewReader(nil)), func() ([]byte, error) { return nil, nil }, nil
}

func (m *mockHomescreenRunner) Run(_ context.Context, args ...string) ([]byte, []byte, error) {
	if len(args) >= 3 && args[0] == "-s" && args[2] == "shell" {
		cmd := strings.Join(args[3:], " ")
		switch {
		case cmd == "dumpsys power":
			return []byte(m.powerOut), nil, nil
		case cmd == "dumpsys window policy":
			return []byte(m.windowOut), nil, nil
		case cmd == "wm size":
			return []byte(m.wmSizeOut), nil, nil
		case cmd == "input keyevent KEYCODE_HOME":
			m.currentPage = "home"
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
	if len(args) >= 4 && args[0] == "-s" && args[2] == "exec-out" && args[3] == "screencap" {
		if m.statusToggle && m.currentPage == "home" {
			// Flip status bar color on subsequent captures of "home" to ensure status bar is ignored.
			m.statusToggle = false
			return makeTestPNG(20, 40, color.RGBA{255, 0, 0, 255}, color.RGBA{10, 20, 30, 255}), nil, nil
		}
		return m.pages[m.currentPage], nil, nil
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

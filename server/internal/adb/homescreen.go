package adb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"strconv"
	"strings"
	"time"
)

// ErrScreenLocked is returned when the target Android device is asleep or on the lockscreen,
// preventing homescreen layout capture on non-rooted devices.
var ErrScreenLocked = errors.New("device screen is locked or asleep")

// HomescreenCapture holds a single captured homescreen page PNG and metadata.
type HomescreenCapture struct {
	Label      string
	Width      int
	Height     int
	PNG        []byte
	CapturedAt time.Time
}

// homescreenSettleDelay controls how long CaptureHomescreen waits after navigation/swipe
// animations; overridden in unit tests for instant execution.
var homescreenSettleDelay = 650 * time.Millisecond

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// IsScreenUnlocked checks via ADB dumpsys whether the device display is awake and unlocked.
func (c *Client) IsScreenUnlocked(ctx context.Context, serial string) (bool, error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return false, errors.New("invalid device serial")
	}

	powerOut, _, powerErr := c.runner.Run(ctx, "-s", cleanSerial, "shell", "dumpsys", "power")
	if powerErr == nil {
		lowerPower := strings.ToLower(string(powerOut))
		if strings.Contains(lowerPower, "mwakefulness=asleep") ||
			strings.Contains(lowerPower, "mwakefulness=dozing") ||
			strings.Contains(lowerPower, "display power: state=off") {
			return false, nil
		}
	}

	winOut, winErr := func() ([]byte, error) {
		out, _, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", "dumpsys", "window", "policy")
		if err == nil && len(bytes.TrimSpace(out)) > 0 {
			return out, nil
		}
		out2, _, err2 := c.runner.Run(ctx, "-s", cleanSerial, "shell", "dumpsys", "window")
		return out2, err2
	}()
	if winErr != nil && powerErr != nil {
		return false, fmt.Errorf("adb check screen state: %w", winErr)
	}

	lowerWin := strings.ToLower(string(winOut))
	for _, lockedToken := range []string{
		"mdreaminglockscreen=true",
		"isstatusbarkeyguard=true",
		"mshowinglockscreen=true",
		"iskeyguardshowing=true",
		"keyguardshowing=true",
		"showing=true",
		"misshowing=true",
		"screenstate=screen_state_off",
	} {
		if strings.Contains(lowerWin, lockedToken) {
			return false, nil
		}
	}
	return true, nil
}

// GetScreenSize queries the device display dimensions in pixels via `wm size`.
func (c *Client) GetScreenSize(ctx context.Context, serial string) (int, int, error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return 0, 0, errors.New("invalid device serial")
	}
	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "shell", "wm", "size")
	if err != nil {
		return 0, 0, fmt.Errorf("adb wm size: %w (%s)", err, strings.TrimSpace(string(stderr)))
	}

	var physW, physH, overW, overH int
	for _, rawLine := range strings.Split(string(stdout), "\n") {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if strings.HasPrefix(line, "Override size:") {
			if w, h, ok := parseWxH(strings.TrimPrefix(line, "Override size:")); ok {
				overW, overH = w, h
			}
		} else if strings.HasPrefix(line, "Physical size:") {
			if w, h, ok := parseWxH(strings.TrimPrefix(line, "Physical size:")); ok {
				physW, physH = w, h
			}
		}
	}
	if overW > 0 && overH > 0 {
		return overW, overH, nil
	}
	if physW > 0 && physH > 0 {
		return physW, physH, nil
	}
	return 0, 0, fmt.Errorf("adb wm size: unrecognized output %q", strings.TrimSpace(string(stdout)))
}

func parseWxH(s string) (int, int, bool) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	w, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

// CaptureScreenshot captures the current device display as a PNG byte slice via `adb exec-out screencap -p`.
func (c *Client) CaptureScreenshot(ctx context.Context, serial string) ([]byte, error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return nil, errors.New("invalid device serial")
	}
	stdout, stderr, err := c.runner.Run(ctx, "-s", cleanSerial, "exec-out", "screencap", "-p")
	if err != nil {
		return nil, fmt.Errorf("adb screencap: %w (%s)", err, strings.TrimSpace(string(stderr)))
	}
	if len(stdout) == 0 {
		return nil, errors.New("adb screencap returned empty output")
	}
	return stdout, nil
}

func (c *Client) sendKeyEvent(ctx context.Context, serial, keycode string) error {
	_, stderr, err := c.runner.Run(ctx, "-s", serial, "shell", "input", "keyevent", keycode)
	if err != nil {
		return fmt.Errorf("adb input keyevent %s: %w (%s)", keycode, err, strings.TrimSpace(string(stderr)))
	}
	return nil
}

func (c *Client) sendSwipe(ctx context.Context, serial string, x1, y1, x2, y2, durationMs int) error {
	_, stderr, err := c.runner.Run(
		ctx,
		"-s", serial,
		"shell", "input", "swipe",
		strconv.Itoa(x1), strconv.Itoa(y1),
		strconv.Itoa(x2), strconv.Itoa(y2),
		strconv.Itoa(durationMs),
	)
	if err != nil {
		return fmt.Errorf("adb input swipe: %w (%s)", err, strings.TrimSpace(string(stderr)))
	}
	return nil
}

// homescreenBodyHash decodes a PNG screenshot, crops out the top status bar (top 5% of height)
// so clock/battery/network changes do not cause false diffs, and hashes the remaining pixels.
func homescreenBodyHash(pngBytes []byte) (string, int, int) {
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		sum := sha256.Sum256(pngBytes)
		return hex.EncodeToString(sum[:]), 0, 0
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		sum := sha256.Sum256(pngBytes)
		return hex.EncodeToString(sum[:]), w, h
	}

	// Exclude the top 5% status bar region (minimum 1px when height > 1).
	statusBarH := h * 5 / 100
	if statusBarH == 0 && h > 1 {
		statusBarH = 1
	}
	startY := b.Min.Y + statusBarH
	if startY >= b.Max.Y {
		startY = b.Min.Y
	}

	hasher := sha256.New()
	var buf [4]byte
	for y := startY; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			buf[0] = byte(r >> 8)
			buf[1] = byte(g >> 8)
			buf[2] = byte(bl >> 8)
			buf[3] = byte(a >> 8)
			_, _ = hasher.Write(buf[:])
		}
	}
	return hex.EncodeToString(hasher.Sum(nil)), w, h
}

// CaptureHomescreen navigates to the launcher home screen, probes for a minus-one screen
// on the left, and swipes rightwards across all pages until the page stops changing or loops.
// It excludes the top status bar from page-change comparisons and imposes no page-count cap.
func CaptureHomescreen(
	ctx context.Context,
	client *Client,
	serial string,
	onPage func(pageNum int),
) ([]HomescreenCapture, error) {
	if client == nil {
		return nil, errors.New("adb: nil client")
	}
	unlocked, err := client.IsScreenUnlocked(ctx, serial)
	if err != nil {
		return nil, err
	}
	if !unlocked {
		return nil, ErrScreenLocked
	}

	width, height, err := client.GetScreenSize(ctx, serial)
	if err != nil {
		return nil, err
	}

	xLeft := width * 18 / 100
	xRight := width * 85 / 100
	if xLeft <= 0 {
		xLeft = 1
	}
	if xRight <= xLeft {
		xRight = width - 1
	}
	yMid := height / 2

	// 1. Go to the default home screen and capture it.
	if err := client.sendKeyEvent(ctx, serial, "KEYCODE_HOME"); err != nil {
		return nil, err
	}
	if err := sleepWithContext(ctx, homescreenSettleDelay); err != nil {
		return nil, err
	}

	homePNG, err := client.CaptureScreenshot(ctx, serial)
	if err != nil {
		return nil, err
	}
	homeHash, imgW, imgH := homescreenBodyHash(homePNG)
	if imgW == 0 || imgH == 0 {
		imgW, imgH = width, height
	}

	var pages []HomescreenCapture
	seen := map[string]bool{homeHash: true}

	// 2. Probe for a minus-one screen by swiping from left to right.
	if err := client.sendSwipe(ctx, serial, xLeft, yMid, xRight, yMid, 280); err != nil {
		return nil, err
	}
	if err := sleepWithContext(ctx, homescreenSettleDelay); err != nil {
		return nil, err
	}

	leftPNG, err := client.CaptureScreenshot(ctx, serial)
	if err != nil {
		return nil, err
	}
	leftHash, leftW, leftH := homescreenBodyHash(leftPNG)
	if leftW == 0 || leftH == 0 {
		leftW, leftH = width, height
	}
	if leftHash != homeHash {
		seen[leftHash] = true
		pages = append(pages, HomescreenCapture{
			Label:      "minus_one",
			Width:      leftW,
			Height:     leftH,
			PNG:        leftPNG,
			CapturedAt: time.Now().UTC(),
		})
		if onPage != nil {
			onPage(len(pages))
		}
		// Return reliably to the default home screen before scanning rightward pages.
		if err := client.sendKeyEvent(ctx, serial, "KEYCODE_HOME"); err != nil {
			return nil, err
		}
		if err := sleepWithContext(ctx, homescreenSettleDelay); err != nil {
			return nil, err
		}
	}

	pages = append(pages, HomescreenCapture{
		Label:      "home",
		Width:      imgW,
		Height:     imgH,
		PNG:        homePNG,
		CapturedAt: time.Now().UTC(),
	})
	if onPage != nil {
		onPage(len(pages))
	}

	// 3. Swipe rightward across all launcher pages until reaching an unchanged or looped page.
	pageNum := 2
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := client.sendSwipe(ctx, serial, xRight, yMid, xLeft, yMid, 280); err != nil {
			return nil, err
		}
		if err := sleepWithContext(ctx, homescreenSettleDelay); err != nil {
			return nil, err
		}

		nextPNG, err := client.CaptureScreenshot(ctx, serial)
		if err != nil {
			return nil, err
		}
		nextHash, nextW, nextH := homescreenBodyHash(nextPNG)
		if nextW == 0 || nextH == 0 {
			nextW, nextH = width, height
		}
		if seen[nextHash] {
			break
		}
		seen[nextHash] = true
		pages = append(pages, HomescreenCapture{
			Label:      fmt.Sprintf("page_%d", pageNum),
			Width:      nextW,
			Height:     nextH,
			PNG:        nextPNG,
			CapturedAt: time.Now().UTC(),
		})
		if onPage != nil {
			onPage(len(pages))
		}
		pageNum++
	}

	return pages, nil
}

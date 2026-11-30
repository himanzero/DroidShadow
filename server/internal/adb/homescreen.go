package adb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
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

// Per-command timeouts prevent a stalled ADB transport (for example over wireless ADB)
// from hanging homescreen capture—and the entire backup job—indefinitely.
var (
	homescreenCommandTimeout    = 12 * time.Second
	homescreenScreenshotTimeout = 20 * time.Second
	homescreenRetryDelay        = 2 * time.Second
	homescreenMaxPageRetries    = 3
)

func isRetryableHomescreenErr(err error) bool {
	if err == nil {
		return false
	}
	return isFatalADBDisconnectErr(err) || errors.Is(err, context.DeadlineExceeded)
}

func (c *Client) runWithTimeout(ctx context.Context, timeout time.Duration, args ...string) ([]byte, []byte, error) {
	if timeout <= 0 {
		return c.runner.Run(ctx, args...)
	}
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stdout, stderr, err := c.runner.Run(cmdCtx, args...)
	if err != nil && ctx.Err() == nil && errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
		return stdout, stderr, fmt.Errorf("adb command timed out after %s: %w", timeout, cmdCtx.Err())
	}
	return stdout, stderr, err
}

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

const (
	screenStateWinSeparator = "__DS_WIN__"
	screenStatePowerScript  = "dumpsys power 2>/dev/null | grep -iE 'mWakefulness=|Display Power: state='"
	screenStateWinFilter    = "mDreamingLockscreen|isStatusBarKeyguard|mShowingLockscreen|isKeyguardShowing|keyguardShowing|showing=|mIsShowing=|screenState="
	screenStateCombinedCmd  = screenStatePowerScript + "; echo '" + screenStateWinSeparator + "'; dumpsys window policy 2>/dev/null | grep -iE '" + screenStateWinFilter + "'; true"
	screenStateFallbackCmd  = "dumpsys window 2>/dev/null | grep -iE '" + screenStateWinFilter + "'; true"
)

// IsScreenUnlocked checks via on-device filtered ADB dumpsys whether the device display
// is awake and unlocked. Filtering on-device avoids transferring large dumpsys payloads
// that can stall over wireless ADB.
func (c *Client) IsScreenUnlocked(ctx context.Context, serial string) (bool, error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return false, errors.New("invalid device serial")
	}

	out, _, err := c.runWithTimeout(ctx, homescreenCommandTimeout, "-s", cleanSerial, "shell", screenStateCombinedCmd)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fmt.Errorf("adb check screen state: %w", err)
	}

	raw := string(out)
	powerPart := raw
	winPart := ""
	if idx := strings.Index(raw, screenStateWinSeparator); idx >= 0 {
		powerPart = raw[:idx]
		winPart = raw[idx+len(screenStateWinSeparator):]
	}

	lowerPower := strings.ToLower(powerPart)
	if strings.Contains(lowerPower, "mwakefulness=asleep") ||
		strings.Contains(lowerPower, "mwakefulness=dozing") ||
		strings.Contains(lowerPower, "display power: state=off") {
		return false, nil
	}

	if strings.TrimSpace(winPart) == "" {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if fbOut, _, fbErr := c.runWithTimeout(ctx, homescreenCommandTimeout, "-s", cleanSerial, "shell", screenStateFallbackCmd); fbErr == nil {
			winPart = string(fbOut)
		}
	}

	lowerWin := strings.ToLower(winPart)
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
	stdout, stderr, err := c.runWithTimeout(ctx, homescreenCommandTimeout, "-s", cleanSerial, "shell", "wm", "size")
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

// CaptureScreenshot captures the current device display as a PNG byte slice.
// Over wireless ADB it writes to a temporary file on the device and transfers it via `adb pull`
// (ADB sync protocol) to avoid `adb exec-out` stdout stalls; over USB it prefers `exec-out screencap -p`
// and falls back to temp-file + `adb pull` if `exec-out` fails.
func (c *Client) CaptureScreenshot(ctx context.Context, serial string) ([]byte, error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return nil, errors.New("invalid device serial")
	}
	if IsWirelessSerial(cleanSerial) {
		return c.captureScreenshotViaPull(ctx, cleanSerial)
	}
	stdout, stderr, err := c.runWithTimeout(ctx, homescreenScreenshotTimeout, "-s", cleanSerial, "exec-out", "screencap", "-p")
	if err == nil && len(stdout) > 0 {
		return stdout, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if pulled, pullErr := c.captureScreenshotViaPull(ctx, cleanSerial); pullErr == nil {
		return pulled, nil
	}
	if err != nil {
		return nil, fmt.Errorf("adb screencap: %w (%s)", err, strings.TrimSpace(string(stderr)))
	}
	return nil, errors.New("adb screencap returned empty output")
}

func (c *Client) captureScreenshotViaPull(ctx context.Context, cleanSerial string) ([]byte, error) {
	remotePath := fmt.Sprintf("/data/local/tmp/ds_homescreen_%d.png", time.Now().UnixNano())
	_, stderr, err := c.runWithTimeout(ctx, homescreenScreenshotTimeout, "-s", cleanSerial, "shell", "screencap", "-p", remotePath)
	if err != nil {
		return nil, fmt.Errorf("adb screencap to temp file: %w (%s)", err, strings.TrimSpace(string(stderr)))
	}
	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _, _ = c.runner.Run(cleanCtx, "-s", cleanSerial, "shell", "rm", "-f", remotePath)
	}()

	tmpDir, err := os.MkdirTemp("", "droidshadow-screencap-*")
	if err != nil {
		return nil, fmt.Errorf("create local screencap temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	localPath := filepath.Join(tmpDir, "screen.png")
	_, stderr, err = c.runWithTimeout(ctx, homescreenScreenshotTimeout, "-s", cleanSerial, "pull", remotePath, localPath)
	if err != nil {
		return nil, fmt.Errorf("adb pull screencap: %w (%s)", err, strings.TrimSpace(string(stderr)))
	}

	data, err := os.ReadFile(localPath)
	if err != nil {
		return nil, fmt.Errorf("read pulled screencap: %w", err)
	}
	if len(data) == 0 {
		return nil, errors.New("adb screencap pull returned empty file")
	}
	return data, nil
}

func (c *Client) sendKeyEvent(ctx context.Context, serial, keycode string) error {
	_, stderr, err := c.runWithTimeout(ctx, homescreenCommandTimeout, "-s", serial, "shell", "input", "keyevent", keycode)
	if err != nil {
		return fmt.Errorf("adb input keyevent %s: %w (%s)", keycode, err, strings.TrimSpace(string(stderr)))
	}
	return nil
}

func (c *Client) sendSwipe(ctx context.Context, serial string, x1, y1, x2, y2, durationMs int) error {
	_, stderr, err := c.runWithTimeout(
		ctx,
		homescreenCommandTimeout,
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

func retryHomescreenAction[T any](
	ctx context.Context,
	client *Client,
	activeSerial *string,
	onRetry func(RetryState),
	fn func(serial string) (T, error),
) (T, error) {
	val, err := fn(*activeSerial)
	if err == nil || ctx.Err() != nil || homescreenMaxPageRetries <= 0 || !isRetryableHomescreenErr(err) {
		return val, err
	}
	for attempt := 1; attempt <= homescreenMaxPageRetries; attempt++ {
		shift := attempt - 1
		if shift > 4 {
			shift = 4
		}
		backoff := homescreenRetryDelay << uint(shift)
		if onRetry != nil {
			nextAt := time.Now().UTC().Add(backoff)
			onRetry(RetryState{
				Attempt:     attempt,
				MaxAttempts: homescreenMaxPageRetries,
				NextRetryAt: &nextAt,
				Stage:       "homescreen",
			})
		}
		if sleepErr := sleepWithContext(ctx, backoff); sleepErr != nil {
			var zero T
			return zero, sleepErr
		}
		if onRetry != nil {
			onRetry(RetryState{
				Attempt:     attempt,
				MaxAttempts: homescreenMaxPageRetries,
				Probing:     true,
				Stage:       "homescreen",
			})
		}
		if IsWirelessSerial(*activeSerial) {
			*activeSerial = ensureWirelessTransportReady(ctx, client, *activeSerial, "")
		}
		val, err = fn(*activeSerial)
		if err == nil || ctx.Err() != nil || !isRetryableHomescreenErr(err) {
			return val, err
		}
	}
	return val, err
}

// CaptureHomescreen navigates to the launcher home screen, probes for a minus-one screen
// on the left, and swipes rightwards across all pages until the page stops changing or loops.
// It excludes the top status bar from page-change comparisons, retries transient per-page ADB
// errors, and returns any pages already captured alongside the error if a later page fails.
func CaptureHomescreen(
	ctx context.Context,
	client *Client,
	serial string,
	onPage func(pageNum int),
) ([]HomescreenCapture, error) {
	return CaptureHomescreenWithRetry(ctx, client, serial, onPage, nil)
}

// CaptureHomescreenWithRetry behaves like CaptureHomescreen while also reporting
// backoff/reconnect attempts through onRetry.
func CaptureHomescreenWithRetry(
	ctx context.Context,
	client *Client,
	serial string,
	onPage func(pageNum int),
	onRetry func(RetryState),
) ([]HomescreenCapture, error) {
	if client == nil {
		return nil, errors.New("adb: nil client")
	}
	activeSerial := serial

	unlocked, err := retryHomescreenAction(ctx, client, &activeSerial, onRetry, func(s string) (bool, error) {
		return client.IsScreenUnlocked(ctx, s)
	})
	if err != nil {
		return nil, err
	}
	if !unlocked {
		return nil, ErrScreenLocked
	}

	type screenDims struct{ w, h int }
	dims, err := retryHomescreenAction(ctx, client, &activeSerial, onRetry, func(s string) (screenDims, error) {
		w, h, e := client.GetScreenSize(ctx, s)
		return screenDims{w: w, h: h}, e
	})
	if err != nil {
		return nil, err
	}
	width, height := dims.w, dims.h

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
	if _, err := retryHomescreenAction(ctx, client, &activeSerial, onRetry, func(s string) (struct{}, error) {
		return struct{}{}, client.sendKeyEvent(ctx, s, "KEYCODE_HOME")
	}); err != nil {
		return nil, err
	}
	if err := sleepWithContext(ctx, homescreenSettleDelay); err != nil {
		return nil, err
	}

	homePNG, err := retryHomescreenAction(ctx, client, &activeSerial, onRetry, func(s string) ([]byte, error) {
		return client.CaptureScreenshot(ctx, s)
	})
	if err != nil {
		return nil, err
	}
	homeHash, imgW, imgH := homescreenBodyHash(homePNG)
	if imgW == 0 || imgH == 0 {
		imgW, imgH = width, height
	}
	homeCapture := HomescreenCapture{
		Label:      "home",
		Width:      imgW,
		Height:     imgH,
		PNG:        homePNG,
		CapturedAt: time.Now().UTC(),
	}

	var pages []HomescreenCapture
	seen := map[string]bool{homeHash: true}

	// 2. Probe for a minus-one screen by swiping from left to right.
	if _, err := retryHomescreenAction(ctx, client, &activeSerial, onRetry, func(s string) (struct{}, error) {
		return struct{}{}, client.sendSwipe(ctx, s, xLeft, yMid, xRight, yMid, 280)
	}); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return []HomescreenCapture{homeCapture}, err
	}
	if err := sleepWithContext(ctx, homescreenSettleDelay); err != nil {
		return nil, err
	}

	leftPNG, err := retryHomescreenAction(ctx, client, &activeSerial, onRetry, func(s string) ([]byte, error) {
		return client.CaptureScreenshot(ctx, s)
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return []HomescreenCapture{homeCapture}, err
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
		if _, err := retryHomescreenAction(ctx, client, &activeSerial, onRetry, func(s string) (struct{}, error) {
			return struct{}{}, client.sendKeyEvent(ctx, s, "KEYCODE_HOME")
		}); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			pages = append(pages, homeCapture)
			return pages, err
		}
		if err := sleepWithContext(ctx, homescreenSettleDelay); err != nil {
			return nil, err
		}
	}

	pages = append(pages, homeCapture)
	if onPage != nil {
		onPage(len(pages))
	}

	// 3. Swipe rightward across all launcher pages until reaching an unchanged or looped page.
	pageNum := 2
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := retryHomescreenAction(ctx, client, &activeSerial, onRetry, func(s string) (struct{}, error) {
			return struct{}{}, client.sendSwipe(ctx, s, xRight, yMid, xLeft, yMid, 280)
		}); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return pages, err
		}
		if err := sleepWithContext(ctx, homescreenSettleDelay); err != nil {
			return nil, err
		}

		nextPNG, err := retryHomescreenAction(ctx, client, &activeSerial, onRetry, func(s string) ([]byte, error) {
			return client.CaptureScreenshot(ctx, s)
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return pages, err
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

# Homescreen Capture & Wireless ADB Resilience Improvements

- **Timestamp**: 2026-12-01 00:28 +08:00
- **Author / Agent**: Antigravity

## Context & Motivation
When triggering an ADB backup with homescreen layout capture enabled (`capture_homescreen=true`) over wireless ADB (`_adb-tls-connect._tcp`), backups experienced three failure modes:
1. **Indefinite hangs**: `CaptureHomescreen` passed the unbounded backup `context.Context` directly to `c.runner.Run(...)` without per-command timeouts.
2. **Wireless ADB stalls on large stdout streams**: Unfiltered `dumpsys power` / `dumpsys window policy` and `adb exec-out screencap -p` consistently timed out (>20s) over wireless ADB on ColorOS (`PGEM10`), whereas on-device `grep` filtering (111 bytes in 3.6s) and `screencap -p /data/local/tmp/...` + `adb pull` (ADB sync protocol) succeeded reliably.
3. **Transient wireless ADB disconnects (`device not found`)**: When wireless debugging flapped mid-backup (`transport_id` churning), `ScanRemoteFiles` failed immediately without retrying, and `CaptureHomescreen` discarded previously captured pages if a later page failed.

## Technical Decisions Made
- **Per-command timeouts (`homescreen.go`)**: Added `runWithTimeout` with `homescreenCommandTimeout = 12 * time.Second` (`dumpsys`, `wm size`, `input`) and `homescreenScreenshotTimeout = 20 * time.Second` (`screencap`, `pull`), keeping the parent backup context active.
- **On-device filtered screen-state check (`homescreen.go`)**: Rewrote `IsScreenUnlocked` to run a single on-device `grep -iE` shell command combining `dumpsys power` and `dumpsys window policy`, with a filtered `dumpsys window` fallback only when `window policy` produces no matches.
- **Wireless temp-file + `adb pull` screenshots (`homescreen.go`)**: `CaptureScreenshot` writes to `/data/local/tmp/ds_homescreen_<ts>.png` and pulls via ADB sync (with best-effort `rm -f` cleanup) directly for wireless serials (`IsWirelessSerial`), while keeping `exec-out screencap -p` for USB with automatic pull fallback.
- **Homescreen single-page retry & partial preservation (`homescreen.go`, `backup.go`)**: Added `retryHomescreenAction` (3 retries with `2s`/`4s`/`8s` exponential backoff and `ensureWirelessTransportReady` reconnect for wireless serials, aligned with `streamRemoteFileWithRetry`). Also added `"exit status 255"` to `isFatalADBDisconnectErr` in `backup.go` because `adb shell` returns exit code 255 with empty stderr when wireless ADB drops mid-command (observed live as `adb screencap to temp file: exit status 255 ()`). If a later page still fails after retries, `CaptureHomescreen` returns all previously captured pages alongside the error, and `BackupDevice` saves those partial pages with a warning (`partial homescreen capture (N pages saved): ...`) instead of discarding them.
- **Wireless `ScanRemoteFiles` disconnect retry (`backup.go`)**: Added `scanRemoteFilesWithRetry` reusing `maxRetries`, `retryBaseDelay`, `isFatalADBDisconnectErr`, and `ensureWirelessTransportReady`, and lifted `activeSerial` initialization above homescreen capture and scanning.

## Files Created or Modified
- `server/internal/adb/homescreen.go`: Per-command timeouts, on-device filtered `IsScreenUnlocked`, wireless/fallback `captureScreenshotViaPull`, `retryHomescreenAction`, and partial page preservation.
- `server/internal/adb/backup.go`: Lifted `activeSerial`, preserved partial homescreen captures on non-fatal error, and added `scanRemoteFilesWithRetry`.
- `server/internal/adb/homescreen_test.go`: Updated mock runner and added `TestCaptureScreenshotWirelessUsesTempFileAndPull`, `TestCaptureHomescreenCommandTimeout`, `TestCaptureHomescreenRetriesTransientPageError`, `TestCaptureHomescreenPreservesPartialPagesOnDisconnect`, and `TestScanRemoteFilesWithRetryWireless`.
- `dev_logs/2026-12-01_homescreen_capture_timeout.md`: Updated engineering log.

## Verification & Testing Results
- Live wireless ADB verification (`PGEM10`):
  - Combined filtered `dumpsys power` + `dumpsys window policy`: `rc=0`, 111 bytes, `3.61s` (down from >20s timeout).
  - `screencap -p /data/local/tmp/...` + `adb pull` + `rm -f`: `rc=0`, `3.87s` + `4.69s` + `3.11s` (down from >20s `exec-out` timeout).
- `cd server && go test -v -run "TestCaptureHomescreen|TestCaptureScreenshotWireless|TestScanRemoteFilesWithRetry" ./internal/adb/...`: All 8 tests passed.
- `cd server && go test ./internal/adb/... ./internal/api/...`: All tests passed (`ok droidshadow/server/internal/adb`, `ok droidshadow/server/internal/api`).

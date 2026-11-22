# Backup Disconnect & Incomplete-Stream Resilience

- **Timestamp**: 2026-11-22T20:20:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

An audit of both USB/Wi-Fi ADB backup and all-wireless Companion backup flows revealed several edge cases when a device disconnects or drops network mid-transfer:

1. **ADB backup (`SkipErrors: true`) could commit incomplete snapshots on disconnect**: `adb_handlers.go` passes `SkipErrors: true` to `adb.BackupDevice`. If the device disconnected mid-pull (e.g., USB unplugged or Wi-Fi ADB dropped), `BackupDevice` treated transport disconnection errors as skippable per-file errors, skipped remaining files, and committed a partial snapshot marked `succeeded`.
2. **ADB stream lacked byte-length verification**: `streamSingleRemoteFile` recorded `res.TotalBytes` without comparing it against the scanned `rf.Size`, risking acceptance of a truncated stream if `adb exec-out cat` exited 0 unexpectedly.
3. **Stale wireless SSE state & leaked in-memory sessions**: When an Android Companion client dropped offline before calling `/commit`, `s.wirelessState` remained stuck in `"syncing"` indefinitely and uncommitted `Session` objects accumulated in `SessionManager` without eviction.
4. **Missing HTTP `ReadTimeout`**: `http.Server` in `main.go` only set `ReadHeaderTimeout`, leaving half-open chunk/payload uploads without a body read deadline.

## Technical Decisions Made

- **ADB Fatal Disconnect Detection & Size Check (`server/internal/adb/backup.go`)**:
  - Added `isFatalADBDisconnectErr` to distinguish transport-level failures (`context.Canceled`, `context.DeadlineExceeded`, `io.ErrUnexpectedEOF`, `device ... not found`, `device offline`, `no devices`, `broken pipe`, `connection reset`, `protocol fault`, `transport error`, `device closed`, `adb server`) from per-file permission/missing errors. Fatal disconnects now cancel the worker pool and abort the backup even when `SkipErrors` is true.
  - Added `res.TotalBytes != rf.Size` check in `streamSingleRemoteFile` to reject truncated streams.
- **Session TTL & Wireless Sync Watchdog (`server/internal/api/session.go`, `sse.go`, `server.go`)**:
  - Added `LastActivity`, `Touch()`, and `CleanupExpired` to `Session` / `SessionManager` (30m uncommitted TTL, 10m committed TTL).
  - Added `startStaleSyncWatcher` (30s ticker) calling `expireStaleSyncAndSessions` to evict expired sessions and reset `wirelessState` to `"idle"` (with SSE broadcast) after 5 minutes of inactivity.
- **HTTP ReadTimeout (`server/cmd/driodshadow/main.go`)**:
  - Set `ReadTimeout: 120 * time.Second` on both the primary HTTP server and the mTLS server (preserving unbounded `WriteTimeout` for SSE and restore streams).

## Files Created or Modified

- `server/internal/adb/backup.go`
- `server/internal/adb/adb_test.go`
- `server/internal/api/session.go`
- `server/internal/api/server.go`
- `server/internal/api/sse.go`
- `server/internal/api/sse_test.go`
- `server/cmd/driodshadow/main.go`
- `dev_logs/2026-11-22_backup_disconnect_resilience.md`

## Verification & Testing Results

- Added unit tests `TestBackupDeviceAbortsOnDisconnectAndRejectsTruncatedStream` (`server/internal/adb/adb_test.go`) and `TestExpireStaleSyncAndSessions` (`server/internal/api/sse_test.go`).
- Executed `cd server && go test ./...`: all packages passed (`internal/adb`, `internal/api`, `internal/chunker`, `internal/crypto`, `internal/launcher`, `internal/repo`, `internal/tlsauth`, `internal/webui`).
- Executed `cd server && go build ./cmd/driodshadow`: succeeded with exit code 0.

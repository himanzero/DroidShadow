# Auto-Resolve Same-Phone Duplicate Wi-Fi Transports on APK-Triggered ADB Backup

- **Timestamp**: 2026-11-23T02:16:30+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

When `POST /api/v1/adb/backup` is triggered from the Android companion app (`serial` omitted), `adb devices` often lists the same physical phone under two concurrent wireless transports (e.g., `192.168.5.205:38265` and `adb-c8dd2c1c-sGLHjH._adb-tls-connect._tcp`), or alongside an unreachable zombie endpoint. Previously, `adb.Client.ResolveDevice(ctx, "")` failed immediately with `multiple devices attached (...); specify --serial`.

## Technical Decisions Made

- **`server/internal/api/adb_handlers.go`**:
  - Added `resolveAutoBackupSerial(ctx, client)` called in `handleADBBackupStart` when `req.Serial` is empty.
  - Filters out hidden zombie Wi-Fi entries, prefers a single USB device if present, probes `GetDeviceInfo` on remaining ready entries to drop unreachable endpoints, and—if all reachable entries share the same `ro.serialno` (`HardwareSerial`)—selects one deterministically (preferring `host:port`).
  - Kept `adb.Client.ResolveDevice` strict when genuinely different devices are attached.

- **`server/internal/api/server.go`**:
  - Updated `defaultDataDir()` with `findRepoDataDir` walking up from both `os.Getwd()` and `os.Executable()`, so `build/DriodShadow.app` (launched with `/` as cwd) also resolves to `<repo>/data/excludes.json` while standalone `/Applications/DriodShadow.app` still falls back to `~/Library/Application Support/DriodShadow/data/`.

## Files Created or Modified

- `server/internal/api/adb_handlers.go`
- `server/internal/api/server.go`
- `server/internal/api/sse_test.go`
- `dev_logs/2026-11-23_adb_resolve_duplicate_wifi_transports.md`

## Verification & Testing Results

- Added `TestHandleADBBackupResolvesSamePhoneMultipleWifiTransports` in `server/internal/api/sse_test.go`.
- `cd server && go test ./internal/api/...`: passed (`18.409s`).

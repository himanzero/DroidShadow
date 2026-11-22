# Reuse protocol-v1 Baselines for PC ADB Incremental Backups

- **Timestamp**: 2026-11-23T01:30:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

When triggering a PC ADB backup from the Android companion app (`POST /api/v1/adb/backup`), files that had already been backed up via wireless companion sync (`Source: "protocol-v1"`) were being re-pulled as duplicates because:
1. `resolveBaseline` in `server/internal/adb/backup.go` skipped all snapshots where `s.Source != "adb"`.
2. `protocol-v1` snapshots store the mTLS pairing `device_id` (e.g., `"oppo-pgem10"`) rather than ADB's `ro.serialno` (`"c8dd2c1c"`).
3. `protocol-v1` records millisecond-precision `MtimeNs`, whereas ADB `stat -c '%Y'` reports whole-second precision, causing `prev.MtimeNs == rf.MtimeNs` to fail for files with non-zero milliseconds.

## Technical Decisions Made

- **Cross-Transport Baseline Resolution (`server/internal/adb/backup.go`)**:
  - Updated `resolveBaseline` to combine matching `"adb"` and `"protocol-v1"` snapshots in newest-first chronological order into `candidates` (instead of letting an older `"adb"` snapshot shadow newer `"protocol-v1"` fallback matches), matching `DeviceID`, `AltDeviceIDs` (e.g., mTLS `device_id`), or `sameDeviceModel(s.DeviceModel, displayModel)` for `protocol-v1`.
  - Added `sameFileMtime(prevNs, remoteNs)` so whole-second ADB `stat` timestamps (`remoteNs % 1e9 == 0`) match millisecond-precision `protocol-v1` timestamps within the same second.
- **Pass `device_id` from Companion & Server Request (`server/internal/api/adb_handlers.go`, `android/.../DriodShadowClient.kt`)**:
  - Added `device_id` to `adbBackupStartReq` and forwarded it as `AltDeviceIDs` to `adb.BackupDevice`.
  - Updated `DriodShadowClient.triggerPcAdbBackup` to include `mtlsStore.deviceId` when available.

## Files Created or Modified

- `server/internal/adb/backup.go`
- `server/internal/adb/adb_test.go`
- `server/internal/api/adb_handlers.go`
- `android/app/src/main/kotlin/com/driodshadow/companion/net/DriodShadowClient.kt`
- `dev_logs/2026-11-23_adb_reuse_protocol_v1_baseline.md`

## Verification & Testing Results

- Added `TestBackupDeviceReusesProtocolV1BaselineWithMillisMtime` in `server/internal/adb/adb_test.go`.
- `cd server && go test ./...`: all Go packages passed (`internal/adb` 0.727s, `internal/api` 19.093s).
- Android Kotlin compilation was not run in this terminal session because no Java runtime is configured on `PATH`.

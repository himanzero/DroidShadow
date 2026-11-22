# Fix Companion Post-ADB File Re-Scan, Mtime Precision, Watchdog Heartbeat & Structured Data Inheritance

- **Timestamp**: 2026-11-22T21:46:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

When an ADB backup completed and invoked `TriggerCompanionSync`, the Android Companion app uploaded personal datasets in seconds and then proceeded to run `FileBackupUploader.syncFiles`. Because ADB snapshots store second-precision `MtimeNs` (`*1e9`) while Android's `File.lastModified()` uses millisecond precision (`*1e6`), `handleSessionManifest` failed to match unchanged files and triggered a full re-scan/upload on the phone. Without `/chunks/exists` heartbeats, the 5-minute wireless watchdog timed out, marked the session interrupted, and left the completed ADB snapshot without personal datasets.

## Technical Decisions Made

- **Structured-Only Mode for ADB-Triggered Companion Sync (`server/internal/adb/client.go`, `android/.../MainActivity.kt`, `MainViewModel.kt`)**:
  - Updated `TriggerCompanionSync` to pass `--ez structured_only true`.
  - Updated `MainActivity` and `MainViewModel.handleRemoteSyncIntent` / `syncSelected` to skip `FileBackupUploader.syncFiles` when `structuredOnly` is true so personal data syncs cleanly in seconds and merges into the just-committed ADB snapshot.
- **Inherit Baseline Personal Structured Datasets (`server/internal/adb/backup.go`, `server/internal/api/session.go`, `server.go`)**:
  - Updated `adb.resolveBaseline` and `BackupDevice` to inherit personal structured datasets (excluding `device_info` and `installed_apps`) from the latest complete baseline snapshot into new ADB snapshots, ensuring no snapshot ever lacks prior personal data even if Companion sync is skipped or fails.
  - Updated `Session` (`BaselineStructured`) and `buildAndWriteSnapshotLocked` to do the same for complete wireless snapshots.
- **Second vs. Millisecond `MtimeNs` Compatibility & Watchdog Heartbeat (`server/internal/api/server.go`, `sse.go`)**:
  - Added `sameFileMetadata` in `server.go` to treat `MtimeNs` as equal when `Size` matches and either side has second-level precision with matching whole seconds.
  - Added `touchWirelessSync()` in `sse.go` and called it from `handleChunksExists` so active chunk checks refresh the wireless watchdog timestamp.

## Files Created or Modified

- `server/internal/adb/client.go`
- `server/internal/adb/backup.go`
- `server/internal/adb/adb_test.go`
- `server/internal/api/session.go`
- `server/internal/api/server.go`
- `server/internal/api/sse.go`
- `server/internal/api/sse_test.go`
- `android/app/src/main/kotlin/com/driodshadow/companion/MainActivity.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/ui/MainViewModel.kt`
- `dev_logs/2026-11-22_structured_only_companion_and_inheritance.md`

## Verification & Testing Results

- Added `TestBackupDeviceInheritsBaselinePersonalStructured` (`adb_test.go`) and `TestSameFileMetadataAndTouchWirelessSync` (`sse_test.go`).
- `cd server && go test ./...`: all Go packages passed.
- `cd android && ./gradlew testDebugUnitTest assembleDebug`: Android unit tests and Debug APK build passed.

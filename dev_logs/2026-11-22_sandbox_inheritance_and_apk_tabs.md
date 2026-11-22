# Wireless Sandbox File Inheritance, Dual-Mode Backup Transparency & 3-Tab Companion UI

- **Timestamp**: 2026-11-22T23:39:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

1. Because Android 11+ prohibits non-root apps from reading `Android/data` and `Android/obb`, wireless snapshots committed by the Companion app previously dropped ~10 GB of sandboxed app data captured by earlier PC ADB snapshots.
2. Users needed the option to trigger a full PC-side ADB backup directly from the Companion app (when USB or Wireless Debugging is active) alongside transparent explanations of both backup modes.
3. The Companion app previously stacked all cards into a single flat scroll list and did not pre-fill the server URL from an already-paired mTLS configuration.

## Technical Decisions Made

- **Preserve `Android/data` & `Android/obb` Across Wireless Commits (`server/internal/api/session.go`, `sse_test.go`)**:
  - Updated `buildAndWriteSnapshotLocked` to inherit baseline `Android/data/` and `Android/obb/` file entries when a non-interrupted wireless session commits files, keeping snapshot sizes consistent without re-transferring chunks.
- **Remote PC ADB Backup Trigger (`android/.../DriodShadowClient.kt`, `BackupModels.kt`, `MainViewModel.kt`)**:
  - Added `triggerPcAdbBackup` (`POST /api/v1/adb/backup` with `include_companion: false`) and `fetchPcAdbBackupStatus` polling with live progress and completion/error banners.
- **3-Tab Companion UI & Pre-Filled Connection Fields (`MainActivity.kt`, `MainViewModel.kt`, `strings.xml`, `values-zh-rCN/strings.xml`)**:
  - Reorganized the UI into 3 top `TabRow` tabs: **Backup** (Mode 1 Wireless mTLS + transparent notice covering `installed_apps` omission, `Android/data`, `Android/obb`, ROM-restricted `Android/media/<pkg>`, and non-app-UID isolation; Mode 2 Trigger PC ADB + transparent USB/Wireless Debugging notice), **Restore** (`RestorePersonalCard`), and **Settings** (mTLS pairing, pre-filled server URL from `MTLSStore` when paired, File Backup + Glob excludes, Background Sync).

## Files Created or Modified

- `server/internal/api/session.go`
- `server/internal/api/sse_test.go`
- `android/app/src/main/kotlin/com/driodshadow/companion/model/BackupModels.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/net/DriodShadowClient.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/ui/MainViewModel.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/MainActivity.kt`
- `android/app/src/main/res/values/strings.xml`
- `android/app/src/main/res/values-zh-rCN/strings.xml`
- `dev_logs/2026-11-22_sandbox_inheritance_and_apk_tabs.md`

## Verification & Testing Results

- Added `TestWirelessCommitInheritsSandboxFilesFromBaseline` in `server/internal/api/sse_test.go`.
- `cd server && go test ./...`: all Go packages passed.
- `cd android && ./gradlew testDebugUnitTest assembleDebug`: unit tests and Debug APK build passed.

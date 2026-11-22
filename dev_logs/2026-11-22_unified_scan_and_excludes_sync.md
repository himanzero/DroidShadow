# Unified Full-Storage Scan & Bidirectional WebUI-APK Excludes Sync

- **Timestamp**: 2026-11-22T22:45:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

Previously, Android Companion file backups only scanned a hardcoded 4-directory allowlist (`DCIM`, `Pictures`, `Documents`, `Download`), causing wireless snapshots committed by the APK to drop all other `/sdcard` directories (e.g., `Music`, `Movies`, custom folders) from the latest snapshot. Additionally, Web UI exclude rules lived solely in `localStorage` without syncing to the Companion app.

## Technical Decisions Made

- **Unified Full-Root Scan & Glob Engine on Android (`FileBackupScanner.kt`, `FileBackupUploader.kt`, `MainViewModel.kt`, `BackgroundSyncWorker.kt`)**:
  - Added `FileBackupScanner.scanAll(rootDir, excludes)` with Kotlin `matchesAnyExclude` and `globMatch` (`*`, `?`, `[...]`, character ranges) matching Go's `adb.matchesAnyExclude` semantics, while preserving permission-safe skipping for inaccessible `Android/data` and `Android/obb`.
  - Updated `FileBackupUploader.syncFiles`, `MainViewModel`, and `BackgroundSyncWorker` to scan the entire `/sdcard` root using rules loaded from `ExcludesStore`.
- **App-Lifecycle Persistence (`ExcludesStore.kt`, `ExcludesSyncReceiver.kt`, `AndroidManifest.xml`)**:
  - Persisted unified exclude rules and `updated_at` timestamp in `/sdcard/Android/data/com.driodshadow.companion/files/excludes.json` (accepting app-lifecycle scoping, backed up mutually with Web UI `localStorage`).
  - Added `ExcludesSyncReceiver` (`ACTION_SYNC_EXCLUDES`) so the server can push updates via `am broadcast` without launching UI or hitting ROM `adb shell` write restrictions on `Android/data`.
- **Server Relay & Web UI Timestamp Sync (`adb/client.go`, `api/adb_handlers.go`, `api/server.go`, `VaultStage.tsx`, `api.ts`)**:
  - Added `ReadCompanionExcludes` / `PushCompanionExcludes` and `GET / PUT /api/v1/adb/excludes` endpoints (keeping `.shadowrepo` vaults completely free of client exclude configs).
  - Updated `VaultStage.tsx` to store `{ items, updatedAt, customized }` in `localStorage`, push immediately on edits, and reconcile timestamps with the connected device on connection and before starting a backup.

## Files Created or Modified

- `android/app/src/main/kotlin/com/driodshadow/companion/data/ExcludesStore.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/ExcludesSyncReceiver.kt`
- `android/app/src/main/AndroidManifest.xml`
- `android/app/src/main/kotlin/com/driodshadow/companion/data/FileBackupScanner.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/data/FileBackupUploader.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/ui/MainViewModel.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/sync/BackgroundSyncWorker.kt`
- `android/app/src/test/kotlin/com/driodshadow/companion/data/FastCdcChunkerTest.kt`
- `server/internal/adb/client.go`
- `server/internal/api/adb_handlers.go`
- `server/internal/api/server.go`
- `web/src/lib/api.ts`
- `web/src/components/VaultStage.tsx`
- `server/internal/webui/dist/`
- `dev_logs/2026-11-22_unified_scan_and_excludes_sync.md`

## Verification & Testing Results

- `cd web && npm run build`: `tsc --noEmit` and `vite build` succeeded cleanly.
- `cd server && go test ./...`: all Go packages passed.
- `cd android && ./gradlew testDebugUnitTest assembleDebug`: unit tests (including `FileBackupScanner scanAll includes all top-level dirs and applies glob excludes`) and Debug APK build passed.

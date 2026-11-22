# Load Unified Companion Excludes When Omitted in ADB Backup Requests

- **Timestamp**: 2026-11-23T02:05:30+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

When the Android companion app triggers `POST /api/v1/adb/backup` ("Trigger PC ADB Backup"), it sends `{"include_companion": false, ...}` without an `excludes` array (`req.Excludes == nil`). Previously, `handleADBBackupStart` fell back strictly to `adb.DefaultExcludes()`, ignoring the user's unified exclude patterns stored on the device (`/sdcard/Android/data/com.driodshadow.companion/files/excludes.json`).

## Technical Decisions Made

- **Server Runtime `data/` Directory & `.gitignore` (`.gitignore`, `server/internal/api/server.go`)**:
  - Added `/data/` and comprehensive OS/Go/Node/Android/Xcode/IDE/log/temp exclusions to `.gitignore`.
  - Added `WithDataDir` and `defaultDataDir()` (supporting `DRIODSHADOW_DATA_DIR`, repo-root `data/`, and isolated temp dir during `testing.Testing()`).
- **Bidirectional Timestamp Sync for `excludes.json` (`server/internal/api/adb_handlers.go`, `web/src/components/VaultStage.tsx`)**:
  - Added `readServerExcludes`, `writeServerExcludes`, and `syncExcludesBetweenServerAndDevice` comparing `data/excludes.json` vs `/sdcard/Android/data/com.driodshadow.companion/files/excludes.json` by `updated_at`, syncing the newer rules to the older side.
  - Updated `GET/PUT /api/v1/adb/excludes` to persist and sync `data/excludes.json` even when no phone is connected, and updated `VaultStage.tsx` to sync with the server on mount and on every edit.
  - Updated `handleADBBackupStart` to run `syncExcludesBetweenServerAndDevice` whenever `req.Excludes == nil` (e.g., APK-triggered PC ADB backups).
- **Documentation (`README.md`, `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`)**:
  - Updated repository structure, architecture overview, and protocol endpoint documentation.

## Files Created or Modified

- `.gitignore`
- `server/internal/api/server.go`
- `server/internal/api/adb_handlers.go`
- `server/internal/api/sse_test.go`
- `web/src/components/VaultStage.tsx`
- `server/internal/webui/dist/*`
- `README.md`, `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`
- `dev_logs/2026-11-23_adb_backup_load_companion_excludes.md`

## Verification & Testing Results

- Added `TestHandleADBBackupUsesCompanionExcludesWhenOmitted` and `TestServerExcludesSyncServerNewerThanDevice` in `server/internal/api/sse_test.go`.
- `cd web && npm run build`: `tsc --noEmit && vite build` succeeded (106 modules, built in 485ms).
- `cd server && go test ./...`: all Go packages passed (`internal/api` 1.777s, `internal/webui` 0.799s).

# User-Configurable ADB Exclude Folders & Patterns

- **Timestamp**: 2026-11-22T21:10:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

Users needed the ability to explicitly specify folders or glob patterns to exclude during ADB backups, while also seeing and being able to customize or remove the system's default exclusions (such as `.thumbnails`, `DCIM/.thumbnails`, `*.tmp`, `.[Cc]ache`, `[Cc]ache`).

## Technical Decisions Made

- **Server API (`server/internal/api/adb_handlers.go`)**:
  - Added `Excludes *[]string` to `adbBackupStartReq`: when `nil` (omitted), `adb.DefaultExcludes()` is used for backwards compatibility; when explicitly provided (including `[]`), the sanitized user list is used as the authoritative exclude list.
  - Added `sanitizeExcludePatterns` to trim whitespace, normalize slashes, strip leading `/sdcard/` or `/`, deduplicate, and reject `..` path traversal.
  - Included `default_excludes` in `currentADBDevicesPayload` (`GET /api/v1/adb/devices`) so the Web UI always stays in sync with server defaults.
- **Web UI (`web/src/components/ExcludesModal.tsx`, `VaultStage.tsx`, `App.tsx`, `api.ts`)**:
  - Added `ExcludesModal` pre-populated with server defaults, supporting free addition/removal of any rule (including system defaults), quick-add presets (`Android/data`, `Android/obb`, `DCIM/Screenshots`, `Download/Temp`), `Reset Defaults`, and `Clear All`.
  - Persisted customized rules in `localStorage` (`driodshadow.adb.excludes.v1`) and passed them to `POST /api/v1/adb/backup`.
  - Added translations across all 8 `web/src/i18n/*.json` locales and rebuilt `server/internal/webui/dist/`.

## Files Created or Modified

- `server/internal/api/adb_handlers.go`
- `server/internal/api/adb_wifi_test.go`
- `web/src/components/ExcludesModal.tsx`
- `web/src/components/VaultStage.tsx`
- `web/src/App.tsx`
- `web/src/lib/api.ts`
- `web/src/i18n/*.json` (8 locales)
- `server/internal/webui/dist/`
- `dev_logs/2026-11-22_user_configurable_adb_excludes.md`

## Verification & Testing Results

- Added `TestSanitizeExcludePatternsAndDefaultExcludes` in `server/internal/api/adb_wifi_test.go`.
- `cd web && npm run build`: `tsc --noEmit` and `vite build` succeeded cleanly.
- `cd server && go test ./...`: all Go packages passed.

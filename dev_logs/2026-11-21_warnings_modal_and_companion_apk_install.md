# Dev Log: Scan Warnings Modal & One-Click Companion APK Install with Reverse Tunnel

- **Timestamp**: 2026-11-21T16:26:00+08:00
- **Author / Agent**: Antigravity
- **Retrospective Coverage**: Commits `8d34c36`, `38ed90a`, and `ce42636`

## Context & Motivation
1. During non-root `/sdcard` ADB backups, Android routinely emits `Permission denied` scan warnings for restricted `Android/data` and `Android/obb` folders. Previously, the Web UI only displayed the warning count without letting users inspect individual warnings or read them in server logs.
2. Installing the Android Companion APK and setting up `adb reverse tcp:<port> tcp:<port>` previously required manual terminal commands (`adb install -r ...` and `adb reverse ...`), creating friction for desktop `.app` users.

## Technical Decisions Made
- **Clickable Scan Warnings Modal & Server Logging (`8d34c36`)**:
  - Updated `server/internal/api/adb_handlers.go` to emit structured server log entries for each warning line whenever an ADB backup completes with warnings.
  - Added `web/src/components/WarningsModal.tsx` (`<dialog>` modal with live keyword filtering, non-root permission hint summary, and one-click "Copy all" clipboard action) and made the warning badge in `web/src/components/VaultStage.tsx` clickable.
  - Added styling in `web/src/styles/editorial.css` and localized labels in `web/src/i18n/en.json` and `web/src/i18n/zh-Hans.json`.
- **One-Click Companion APK Install & Reverse Tunnel (`38ed90a`, `ce42636`)**:
  - Added `InstallAPK` (`adb -s <serial> install -r <apk>`) and `ReversePort` (`adb -s <serial> reverse tcp:<port> tcp:<port>`) in `server/internal/adb/client.go`.
  - Added `POST /api/v1/adb/install-companion` in `server/internal/api/adb_handlers.go` (`handleADBInstallCompanion` and `findCompanionAPK` searching local build paths, executable directory, and macOS `.app/Contents/Resources/`).
  - Updated `scripts/build_macos_app.sh` to copy `DriodShadow-v0.3.1-debug.apk` into `Contents/Resources/` **before** `codesign` runs, preventing code signature invalidation on macOS.
  - Added the **Install Phone App** button and status banner in `web/src/components/VaultStage.tsx` + `installCompanionAPK` in `web/src/lib/api.ts`.

## Files Created or Modified
- `web/src/components/WarningsModal.tsx` (Created in `8d34c36`)
- `web/src/components/VaultStage.tsx`, `web/src/styles/editorial.css`, `web/src/lib/api.ts` (Modified)
- `web/src/i18n/en.json`, `web/src/i18n/zh-Hans.json` (Modified)
- `server/internal/adb/client.go`, `server/internal/adb/adb_test.go` (Modified)
- `server/internal/api/server.go`, `server/internal/api/adb_handlers.go`, `server/internal/api/adb_wifi_test.go` (Modified)
- `scripts/build_macos_app.sh` (Modified in `38ed90a` and `ce42636`)
- `server/internal/webui/dist/*` (Rebuilt embedded assets)
- `dev_logs/2026-11-21_warnings_modal_and_companion_apk_install.md` (Created)

## Verification & Testing Results
- Verified via commit history (`8d34c36`, `38ed90a`, `ce42636`) and current `server/internal/adb` and `server/internal/api` test suites (`go test -count=1 ./...` passing across all packages).

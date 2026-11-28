# Bundled ADB Resolution, macOS App Bundling, and Cross-Platform Release Workflow

- **Timestamp**: 2026-11-28T09:31:46+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

DriodShadow previously relied exclusively on `exec.LookPath("adb")` to locate the `adb` binary from the system `PATH`. For non-developer desktop users (especially on Windows and macOS, or users in regions where downloading Google's `platform-tools` at runtime is unreliable), requiring manual `adb` installation and `PATH` configuration creates friction.

## Technical Decisions Made

1. **Executable-Relative Bundled ADB Lookup (`server/internal/adb/client.go`)**:
   - Updated `NewClient("")` to resolve the running executable path (`os.Executable()` + `filepath.EvalSymlinks`) and probe `<exeDir>/adb(.exe)`, `<exeDir>/bin/adb(.exe)`, and `<exeDir>/platform-tools/adb(.exe)` before falling back to `exec.LookPath("adb")`.
   - On Unix systems, candidate files are verified to be non-directories with executable permission bits (`0o111`).
2. **macOS `.app` Bundling Support (`scripts/build_macos_app.sh`)**:
   - Added `--adb <path>` (and `DRIODSHADOW_ADB_BIN` environment variable fallback) to copy a provided `adb` binary into `DriodShadow.app/Contents/MacOS/adb` with `+x` permissions prior to ad-hoc `codesign`.
3. **Cross-Platform GitHub Actions Release Workflow (`.github/workflows/release.yml`)**:
   - Added `release.yml` triggered on `v*` tags and `workflow_dispatch` to build Linux (`amd64`), Windows (`amd64`), and macOS (`DriodShadow.app`) release archives with minimal official `adb` binaries (`adb` / `adb.exe` + `AdbWinApi.dll` + `AdbWinUsbApi.dll`) and `ADB_NOTICE.txt` bundled alongside `SHA256SUMS.txt`.

4. **OS-Aware ADB Environment Detection & Web UI Guide (`server/internal/api/adb_handlers.go`, `web/`)**:
   - Extended `/api/v1/adb/devices` payload with `host_os`, `host_arch`, and `adb_path` (via `Client.BinaryPath()`).
   - Added `web/src/components/ADBEnvGuide.tsx` to display the detected OS/architecture, platform-specific install command (`brew` / `winget` / `apt`) with one-click copy, wireless mTLS fallback notice, and a **Re-detect ADB** button.
   - Integrated `ADBEnvGuide` into `VaultStage.tsx` (shown when `adb` is unavailable) and `DiagnosticsPanel.tsx` (which also displays `Host Environment`, `ADB Binary Path`, and a **Re-detect ADB** button).
   - Updated all 8 i18n locale files (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`).

## Files Created or Modified

- `server/internal/adb/client.go`: Added `resolveADBBinaryInDir`, `isUsableADBBinary`, and `Client.BinaryPath()`; updated `NewClient` lookup order.
- `server/internal/adb/adb_test.go`: Added `TestResolveADBBinaryInDir` unit tests.
- `server/internal/api/adb_handlers.go`: Added `host_os`, `host_arch`, and `adb_path` to `buildADBDevicesPayload`.
- `scripts/build_macos_app.sh`: Added `--adb` / `DRIODSHADOW_ADB_BIN` bundling into `Contents/MacOS/adb`.
- `.github/workflows/release.yml`: Created cross-platform CI build and GitHub Release workflow.
- `web/src/lib/api.ts`: Extended `ADBDevicesResponse` with `host_os`, `host_arch`, and `adb_path`.
- `web/src/components/ADBEnvGuide.tsx`: Created OS-aware ADB installation guide and re-detection component.
- `web/src/components/VaultStage.tsx`: Rendered `ADBEnvGuide` when `adb` is unavailable.
- `web/src/components/DiagnosticsPanel.tsx`: Added host environment, ADB binary path, re-detect button, and `ADBEnvGuide`.
- `web/src/App.tsx`: Passed `onRefreshADB` to `DiagnosticsPanel`.
- `web/src/i18n/*.json`: Added localized strings across all 8 locales.
- `dev_logs/2026-11-28_bundled_adb_and_release_workflow.md`: Recorded this milestone.

## Verification & Testing Results

- `cd web && npm run build`: Passed (`tsc --noEmit && vite build`).
- `cd server && go test ./internal/adb/... ./internal/api/...`: Passed (`adb` 3.510s, `api` 2.281s).
- `bash -n scripts/build_macos_app.sh && ./scripts/build_macos_app.sh --help`: Passed.

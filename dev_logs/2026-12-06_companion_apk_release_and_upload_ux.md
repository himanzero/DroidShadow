# Dev Log: Companion APK CI Packaging, Release Signing, and Upload UX

**Date**: 2026-12-06  
**Author / Agent**: Antigravity  

## 1. Context & Motivation
Previously, GitHub Actions (`release.yml`) built Linux, Windows, and macOS archives with bundled `adb`, but did not build or bundle the Android Companion APK. Additionally, `findCompanionAPK` hardcoded `DroidShadow-v0.1.0-debug.apk`, and clicking "Install Phone App" in the Web UI on source checkouts without a local Gradle build immediately surfaced a developer-centric error (`build android/ first with ./gradlew assembleDebug`).

## 2. Technical Decisions Made
- **Environment-Driven Release Signing & Dynamic APK Naming (`android/app/build.gradle.kts`)**:
  - Replaced the hardcoded `DroidShadow-v0.1.0` archive name with a dynamic version tag derived from `defaultConfig.versionName` (emitting `DroidShadow-v0.1.2-005-release.apk` / `DroidShadow-v0.1.2-005-debug.apk`).
  - Added a `release` `signingConfig` reading `DROIDSHADOW_KEYSTORE_PATH`, `DROIDSHADOW_KEYSTORE_PASSWORD`, `DROIDSHADOW_KEY_ALIAS`, and `DROIDSHADOW_KEY_PASSWORD`. When absent, local builds remain unaffected.
- **GitHub Actions Android Job & Bundling (`.github/workflows/release.yml`, `scripts/build_macos_app.sh`)**:
  - Added `build-android` (`ubuntu-latest`, JDK 17): decodes `ANDROID_KEYSTORE_BASE64` and builds signed `assembleRelease` when all 4 signing secrets are configured, or falls back to `assembleDebug` otherwise.
  - Updated `build-linux`, `build-windows`, and `build-macos` to depend on `build-android` and bundle the emitted APK alongside the server binary (and into `DroidShadow.app/Contents/Resources/` via `scripts/build_macos_app.sh`).
  - `publish-release` now also attaches the standalone `.apk` to GitHub Releases.
- **Flexible APK Discovery & Multipart Upload (`server/internal/api/adb_handlers.go`)**:
  - `findCompanionAPK` / `findBestAPKInDir` now search release and debug directories/executable neighbors for `DroidShadow*.apk` (ignoring `*-unsigned.apk`), preferring signed release builds over debug builds.
  - Added `companion_apk_available` and `companion_apk_name` to `GET /api/v1/adb/devices`.
  - Extended `POST /api/v1/adb/install-companion` to accept `multipart/form-data` `.apk` uploads (saved to a temporary file, installed via `adb install -r`, and removed on completion) and return `companion_apk_missing` when no local APK is available.
- **Guided Web UI Flow (`web/src/components/VaultStage.tsx`, `web/src/lib/api.ts`, `web/src/i18n/*.json`)**:
  - When `companion_apk_available === false`, clicking "Install Phone App" opens an inline guide offering: (1) local `.apk` file picker upload & install, (2) direct link to GitHub Releases, and (3) a collapsed developer-only source build hint. Synced all 8 locale JSON files.

## 3. Files Created or Modified
- `android/app/build.gradle.kts`
- `.github/workflows/release.yml`
- `scripts/build_android_apk.sh`: Added helper script supporting `--init-keystore`, `--debug`, `--release` (defaulting to `$HOME/keys/droidshadow-release.jks` and alias `droidshadow`, with interactive password prompt), `--test`, and `--install`.
- `scripts/build_macos_app.sh`
- `server/internal/api/adb_handlers.go`, `server/internal/api/adb_wifi_test.go`
- `web/src/lib/api.ts`, `web/src/components/VaultStage.tsx`, `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`, `server/internal/webui/dist/`
- `docs/PROTOCOL.md`, `README.md`
- `dev_logs/2026-12-06_companion_apk_release_and_upload_ux.md`

## 4. Verification & Testing Results
- `cd web && npm run build`: Passed (`tsc --noEmit && vite build`).
- `cd server && go test -race -count=1 ./internal/adb/... ./internal/api/... ./internal/webui/...`:
  - `ok droidshadow/server/internal/adb (8.865s)`
  - `ok droidshadow/server/internal/api (4.547s)`
  - `ok droidshadow/server/internal/webui (1.931s)`
- `cd android && ./gradlew assembleDebug`: Passed (`BUILD SUCCESSFUL in 14s`), emitting `android/app/build/outputs/apk/debug/DroidShadow-v0.1.2-005-debug.apk`.

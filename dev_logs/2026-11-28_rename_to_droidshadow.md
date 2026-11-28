# Rename Project from DriodShadow to DroidShadow

- **Timestamp**: 2026-11-28 12:39 +08:00
- **Author / Agent**: Antigravity (AI Engineering Assistant)

## Context & Motivation
The product name and codebase identifiers were previously misspelled as `DriodShadow` (`i` and `o` transposed), whereas the intended brand and remote Git repository name is `DroidShadow`. Before external distribution of `v0.1.0`, all user-facing branding, code identifiers, package names, build scripts, and visual assets were standardized to `DroidShadow`.

## Technical Decisions Made
- **Global Identifier & Path Rename**: Renamed all files, directories, Go module (`droidshadow/server`), Android package (`com.droidshadow.companion`), macOS app (`DroidShadow.app` / `DroidShadowMenuBar.swift`), Web UI 8-language locales, Android 8-language strings, GitHub Release workflow, and documentation to `DroidShadow`.
- **Vault Backward Compatibility**:
  - Kept FastCDC `GearSeed` as `"driodshadow-fastcdc-gear-v1"` in both Go (`server/internal/chunker/fastcdc.go`) and Kotlin (`FastCdcChunker.kt`) so existing vaults retain 100% chunk-boundary deduplication parity and golden vector tests pass byte-for-byte.
  - Added a legacy AAD fallback (`"driodshadow-key-v1:" + repoID`) in `crypto.UnwrapMasterKey` so vaults initialized prior to the rename remain unlockable without migration.
- **Visual Assets Refresh**: Regenerated `docs/assets/social-preview.png` (1280x640), `docs/assets/android-companion.png`, `docs/assets/webui-twilight.png`, and `docs/assets/webui-pearl.png` with exact `DroidShadow` branding.

## Files Created or Modified
- Renamed: `.agents/skills/droidshadow_dev_guide/`, `server/cmd/droidshadow/`, `macos/DroidShadowMenuBar.swift`, `android/app/src/main/kotlin/com/droidshadow/`, `android/app/src/test/kotlin/com/droidshadow/`, `DroidShadowClient.kt`
- Updated: 95 tracked files across `server/`, `web/`, `android/`, `macos/`, `scripts/`, `.github/`, `docs/`, `key_decisions/`, and `README.md`
- Updated assets: `docs/assets/social-preview.png`, `docs/assets/webui-twilight.png`, `docs/assets/webui-pearl.png`, `docs/assets/android-companion.png`
- Updated embedded Web UI build: `server/internal/webui/dist/`

## Verification & Testing Results
- `cd web && npm run build`: Passed (`tsc --noEmit && vite build`).
- `cd server && go test ./...`: All packages passed (`adb`, `api`, `chunker`, `crypto`, `launcher`, `repo`, `tlsauth`, `webui`).
- `cd android && ./gradlew testDebugUnitTest assembleDebug`: All 17 unit tests passed; generated `DroidShadow-v0.1.0-debug.apk`.
- `swiftc -parse macos/DroidShadowMenuBar.swift`: Passed.

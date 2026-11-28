# Dev Log: Dynamic Companion APK Version Display in HeroHeader

- **Timestamp**: 2026-11-28T23:15:30+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
`android/app/build.gradle.kts` had been bumped previously while `HeroHeader` in `MainActivity.kt` still hardcoded `"v0.1.0 (001)"`, and the project version needed to be bumped to `0.1.0 (003)` (`versionCode = 3`) across Android, server health API, and Web UI fallback.

## Technical Decisions Made
- Read `versionName` dynamically from `PackageManager.getPackageInfo(context.packageName, 0)` (with `"0.1.0 (003)"` fallback) and render `"v$versionName"` in `HeroHeader` so UI version text stays in sync with Gradle `versionName`.
- Updated `versionCode = 3` and `versionName = "0.1.0 (003)"` in `android/app/build.gradle.kts`, `handleHealth` in `server/internal/api/server.go`, and footer fallback in `web/src/App.tsx` (rebuilt `server/internal/webui/dist`).

## Files Created or Modified
- `android/app/build.gradle.kts`: Bumped `versionCode` to `3` and `versionName` to `"0.1.0 (003)"`.
- `android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt`: Replaced hardcoded `"v0.1.0 (001)"` with dynamic `PackageManager` `versionName` lookup (`"0.1.0 (003)"` fallback).
- `server/internal/api/server.go`: Updated `handleHealth` version string to `"0.1.0 (003)"`.
- `web/src/App.tsx` & `server/internal/webui/dist/`: Updated fallback version string to `'0.1.0 (003)'` and rebuilt embedded Web UI assets.
- `dev_logs/2026-11-28_apk_version_display.md`: Added this dev log.

## Verification & Testing Results
- Rebuilt Web UI (`cd web && npm run build`), compiled Android debug APK (`cd android && ./gradlew assembleDebug`), and ran all Go tests (`cd server && go test ./...`).

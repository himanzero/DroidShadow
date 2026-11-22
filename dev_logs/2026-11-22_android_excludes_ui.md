# Android Companion UI: Full-Storage Scan Scope & Exclude Pattern Editor

- **Timestamp**: 2026-11-22T23:01:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

While the Android scanner backend (`FileBackupScanner.scanAll` and `ExcludesStore`) had been updated to scan `/sdcard` with unified exclude rules, `MainActivity.kt` still rendered the legacy 4-directory `FilterChip` allowlist and lacked any UI to view or edit Glob exclude patterns on the phone.

## Technical Decisions Made

- **ViewModel Exclude Management (`MainViewModel.kt`)**:
  - Added `excludePatterns` to `MainUiState`, loaded and refreshed from `ExcludesStore.load(ctx)`.
  - Added `addExcludePattern`, `removeExcludePattern`, `resetDefaultExcludes`, and `clearAllExcludes`, each saving with `System.currentTimeMillis()` so edits made on the phone sync back to the PC Web UI on the next connection.
  - Updated `hasFiles` / `doFileBackup` checks to reflect full `/sdcard` scanning regardless of `selectedBackupDirs`.
- **Compose UI (`MainActivity.kt`, `strings.xml`, `values-zh-rCN/strings.xml`)**:
  - Replaced the 4-directory `FilterChip` selector in `FileBackupCard` with a clear `Scan Scope: Full Shared Storage (/sdcard)` label and a complete Exclude Patterns editor (input field, `Add` button, regex misinput warning, removable `FlowRow` chips, `Reset Defaults`, and `Clear`).

## Files Created or Modified

- `android/app/src/main/kotlin/com/driodshadow/companion/MainActivity.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/ui/MainViewModel.kt`
- `android/app/src/main/res/values/strings.xml`
- `android/app/src/main/res/values-zh-rCN/strings.xml`
- `dev_logs/2026-11-22_android_excludes_ui.md`

## Verification & Testing Results

- `cd android && ./gradlew testDebugUnitTest assembleDebug`: passed and built the updated Debug APK.

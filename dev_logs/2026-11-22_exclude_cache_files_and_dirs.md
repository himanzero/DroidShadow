# Dev Log: Exclude `(.)C(c)ache` Files and Directories Across ADB & Wireless Scans

- **Timestamp**: 2026-11-22T20:16:00+08:00
- **Author / Agent**: Antigravity

## 1. Context & Motivation
- Users should not back up transient `cache`, `Cache`, `.cache`, or `.Cache` files or directories on `/sdcard` (for example app-created `Cache/` folders or standalone `cache` files), while non-exact substrings like `mycache.txt` must remain preserved.
- In `server/internal/adb/client.go`, `DefaultExcludes()` previously only excluded `.thumbnails`, `DCIM/.thumbnails`, and `*.tmp`.
- In `android/app/src/main/kotlin/com/driodshadow/companion/data/FileBackupScanner.kt`, directories named `cache`/`Cache` and dot-prefixed entries (`.cache`/`.Cache`) were excluded, but regular files named `cache` or `Cache` were not filtered.

## 2. Technical Decisions Made
- **ADB Scan (`server/internal/adb/client.go`)**: Added `".[Cc]ache"` and `"[Cc]ache"` to `DefaultExcludes()`. Because `matchesAnyExclude` checks both `path.Base(relPath)` and every directory segment via `path.Match`, both files and entire directory subtrees named `cache`, `Cache`, `.cache`, or `.Cache` are excluded without matching substrings like `mycache.txt`.
- **Android Wireless Scan (`FileBackupScanner.kt`)**: Added `EXCLUDED_FILE_NAMES = setOf("cache")` and checked `name.lowercase() in EXCLUDED_FILE_NAMES` in the regular-file branch, matching the directory filter behavior while dot-prefixed `.cache`/`.Cache` entries remain excluded by `name.startsWith(".")`.

## 3. Files Created or Modified
- `server/internal/adb/client.go`
- `server/internal/adb/adb_test.go`
- `android/app/src/main/kotlin/com/driodshadow/companion/data/FileBackupScanner.kt`
- `android/app/src/test/kotlin/com/driodshadow/companion/data/FastCdcChunkerTest.kt`
- `dev_logs/2026-11-22_exclude_cache_files_and_dirs.md`

## 4. Verification & Testing Results
- `cd server && go test -count=1 ./...`: All 8 packages passed (`adb` including updated `TestScanRemoteFilesAndExcludes`).
- `cd android && JAVA_HOME=/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home ./gradlew testDebugUnitTest`: `BUILD SUCCESSFUL` (all unit tests passed, including updated `FileBackupScanner` test cases).

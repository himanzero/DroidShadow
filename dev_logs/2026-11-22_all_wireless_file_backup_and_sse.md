# All-Wireless Incremental File Backup (mTLS) & Live Wireless SSE Progress

## 1. Timestamp & Author / Agent

- **Timestamp**: 2026-11-22 00:28 (UTC+8)
- **Author / Agents**: DriodShadow Swarm (`android-engine`, `server-web-sse`, `verifier`, `coordinator`)

---

## 2. Context & Motivation

Previously, DriodShadow supported cable-free LAN mTLS sync for structured personal datasets (Contacts, SMS, Call Logs, Calendar), while `/sdcard` photo and file incremental backups still required USB or Wi-Fi ADB. In addition, the Web UI's `.vault-wireless-zone` surfaced paired mTLS devices but had no live server-pushed progress telemetry while a companion session was actively uploading over Wi-Fi.

This milestone completes end-to-end **All-Wireless Incremental File Backup** across Android, Go server, and Web UI:
1. Byte-for-byte compatible pure-Kotlin **FastCDC + BLAKE3** chunking and `/sdcard` scanning on Android so wireless backups share chunk deduplication and incremental baselines seamlessly with USB ADB snapshots.
2. Android storage permissions (`MANAGE_EXTERNAL_STORAGE` / `READ_EXTERNAL_STORAGE`), `FileBackupCard` UI, incremental file upload orchestration (`FileBackupUploader`), and `FOREGROUND_SERVICE_TYPE_DATA_SYNC` progress notifications for reliable background WorkManager sync.
3. Real-time `wireless_sync` SSE progress streaming from the Go server into the Web UI's `.vault-wireless-zone` across all 8 locales.

---

## 3. Technical Decisions Made

1. **Dependency-Free Pure-Kotlin BLAKE3-256 & Streaming FastCDC (`Blake3.kt`, `FastCdcChunker.kt`)**:
   - Implemented BLAKE3-256 and Gear-table FastCDC (`MinSize = 512 KiB`, `AvgSize = 1 MiB`, `MaxSize = 4 MiB`, `GearSeed = "driodshadow-fastcdc-gear-v1"`, `gearWarmupBytes = 64`) in pure Kotlin without external native/Maven dependencies so offline Android builds remain reliable.
   - Uses a single reusable 4 MiB buffer for streaming chunking to prevent OOM on large videos and high-resolution media.
2. **Two-Pass Streaming File Uploader (`FileBackupUploader.kt`)**:
   - Shared between foreground `MainViewModel.syncSelected()` and background `BackgroundSyncWorker` using `lastSnapshotId = "latest"`.
   - Diffs scanned files (`DCIM`, `Pictures`, `Documents`, `Download`, excluding hidden entries, caches/thumbnails, `Android/data`, `Android/obb`, and symlinks) via `POST /api/v1/sessions/{id}/manifest`, batch-checks chunks via `POST /api/v1/chunks/exists` (500 per batch) with an in-session `knownServerChunks` cache, uploads only missing chunks via `PUT /api/v1/chunks/{hash}`, and registers files in batches of 50 via `POST /api/v1/sessions/{id}/files`.
3. **Android 14+ Foreground Service Data Sync**:
   - Declared `MANAGE_EXTERNAL_STORAGE`, `READ_EXTERNAL_STORAGE` (`maxSdkVersion="32"`), `POST_NOTIFICATIONS`, `FOREGROUND_SERVICE`, `FOREGROUND_SERVICE_DATA_SYNC`, and WorkManager `SystemForegroundService` (`foregroundServiceType="dataSync"`, `tools:node="merge"`).
   - `BackgroundSyncWorker` calls `setForeground(...)` with 500ms-throttled progress notifications guarded by `POST_NOTIFICATIONS` permission checks.
4. **Throttled `wireless_sync` SSE Telemetry & Late-Join Replay (`server/internal/api/sse.go`, `server.go`)**:
   - Added `WirelessSyncState` broadcast on `event: wireless_sync` across session `start`, `manifest`, `chunks`, `files`, `structured`, and `committed` phases, plus vault reset to `idle`.
   - Emits immediately on phase transitions, file completion, structured puts, and commits; throttles repeated chunk/file uploads to `250ms` to prevent SSE flooding.
   - Late-joining SSE clients immediately receive the active `wireless_sync` state if a sync is currently in progress (`state == "syncing"`).
5. **Web UI Live Progress & Full 8-Locale i18n (`VaultStage.tsx`, `App.tsx`, `web/src/i18n/*.json`)**:
   - `App.tsx` subscribes to `onWirelessSync`, passes `wirelessSync` to `VaultStage`, and refreshes snapshots / selects `snapshot_id` on `committed`.
   - `VaultStage` renders a live progress bar (device name, localized phase, chunks/bytes/percentage) in `.vault-wireless-zone` while `syncing`, and a subtle completion banner that auto-clears after 6 seconds.
   - Added 8 `stage.wireless*` keys to all 8 locale files (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`) with zero hardcoded user-facing strings.

---

## 4. Files Created or Modified

### Android Companion (`android/`)
- **Created**:
  - `android/app/src/main/kotlin/com/driodshadow/companion/data/Blake3.kt`
  - `android/app/src/main/kotlin/com/driodshadow/companion/data/FastCdcChunker.kt`
  - `android/app/src/main/kotlin/com/driodshadow/companion/data/FileBackupScanner.kt`
  - `android/app/src/main/kotlin/com/driodshadow/companion/data/FileBackupUploader.kt`
  - `android/app/src/test/kotlin/com/driodshadow/companion/data/FastCdcChunkerTest.kt`
- **Modified**:
  - `android/app/src/main/AndroidManifest.xml`
  - `android/app/src/main/kotlin/com/driodshadow/companion/model/BackupModels.kt`
  - `android/app/src/main/kotlin/com/driodshadow/companion/net/DriodShadowClient.kt`
  - `android/app/src/main/kotlin/com/driodshadow/companion/ui/MainViewModel.kt`
  - `android/app/src/main/kotlin/com/driodshadow/companion/MainActivity.kt`
  - `android/app/src/main/kotlin/com/driodshadow/companion/sync/BackgroundSyncWorker.kt`
  - `android/app/src/main/res/values/strings.xml`
  - `android/app/src/main/res/values-zh-rCN/strings.xml`

### Go Server (`server/`)
- **Created**:
  - `server/internal/api/sse_test.go`
- **Modified**:
  - `server/internal/api/sse.go`
  - `server/internal/api/server.go`
  - `server/internal/webui/dist/` (rebuilt embedded Web UI assets)

### Web UI (`web/`)
- **Modified**:
  - `web/src/lib/api.ts`
  - `web/src/App.tsx`
  - `web/src/components/VaultStage.tsx`
  - `web/src/styles/editorial.css`
  - `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`

### Documentation & Dev Logs
- **Modified**:
  - `docs/ARCHITECTURE.md`
  - `docs/PROTOCOL.md`
  - `README.md`
- **Created**:
  - `dev_logs/2026-11-22_all_wireless_file_backup_and_sse.md`

---

## 5. Verification & Testing Results

All three implementation slices were independently audited and verified by `@verifier` (board posts #7, #9, #11):

1. **Android FastCDC / BLAKE3 / Scanner & Uploader (Step 2 — #7, Step 3 — #11)**:
   - Verified byte-for-byte FastCDC chunk boundaries and BLAKE3 hashes against Go `server/internal/chunker/fastcdc.go` on deterministic payloads (including >5 MiB multi-chunk payloads and official BLAKE3 vectors), plus `FileBackupUploader` deduplication and manifest diffing.
   - Verified 100% i18n key parity (98/98 keys) between `values/strings.xml` and `values-zh-rCN/strings.xml`.
   - `cd android && JAVA_HOME=/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home ./gradlew testDebugUnitTest assembleDebug --rerun-tasks`: **BUILD SUCCESSFUL** (15/15 unit tests passed; `DriodShadow-v0.3.1-debug.apk` built cleanly).
2. **Go Server SSE & Web UI Live Progress (Step 4 — #9)**:
   - Verified `TestWirelessSyncSSELifecycle` (full start/manifest/chunks/files/structured/commit SSE sequence + late-join replay) and `250ms` upload throttling.
   - Verified 8-locale i18n parity across `web/src/i18n/*.json` with zero hardcoded strings.
   - `cd web && npm run build` (`tsc --noEmit && vite build`): **0 errors**, embedded `server/internal/webui/dist/` updated.
   - `cd server && go test -count=1 ./...`: **All packages PASS** (`adb`, `api`, `chunker`, `crypto`, `launcher`, `repo`, `tlsauth`, `webui`).

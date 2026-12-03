# Two-Way Homescreen Capture Preference Sync & Companion Toggle

## 1. Timestamp & Author / Agent
- **Timestamp**: 2026-12-04 01:42 +08:00
- **Author / Agent**: Antigravity (AI Engineering Assistant)

## 2. Context & Motivation
Previously, the PC Web UI's "Capture homescreen layout" checkbox (`VaultStage.tsx`) was persisted solely in browser `localStorage` (`droidshadow.captureHomescreen`). When a user triggered a remote PC ADB backup from the Android Companion App (`TriggerPcAdbBackupReq`), the request omitted `capture_homescreen`, causing the Go server to decode it as `false` and ignore the PC-side setting. Users also had no way to view or toggle homescreen layout capture from the Android Companion App itself.

## 3. Technical Decisions Made
- **Dedicated `adb_prefs.json` & `/api/v1/adb/prefs` Endpoints**: Introduced an independent preference config (`CompanionPrefsConfig` with `capture_homescreen` and `updated_at`) rather than sharing `excludes.json`'s single timestamp, preventing unrelated LWW overwrites between exclude rules and homescreen capture settings.
- **Tri-Channel Bidirectional Sync (HTTP + ADB Broadcast + SSE)**:
  - **Server**: Persists `data/adb_prefs.json` under `prefsMu`, exposes `GET`/`PUT /api/v1/adb/prefs`, compares `updated_at` timestamps with `/sdcard/Android/data/com.droidshadow.companion/files/adb_prefs.json` via `ReadCompanionPrefs` / `PushCompanionPrefs` (`ACTION_SYNC_ADB_PREFS`), and broadcasts live `adb_prefs` SSE events so open Web UI tabs update immediately.
  - **Backup Fallback vs. Explicit Override**: Changed `adbBackupStartReq.CaptureHomescreen` from `bool` to `*bool`. Omitting `capture_homescreen` falls back to server/device synced `adb_prefs.json`, while explicitly sending `true` or `false` (such as the Web UI lock-screen prompt's "Skip homescreen for this backup") is honored directly.
  - **Web UI**: Added `droidshadow.adb.prefs.v1` timestamped storage (with automatic migration from legacy `droidshadow.captureHomescreen`), syncing on mount, device connect, SSE `adb_prefs` events, toggle, and immediately before starting a backup.
  - **Android Companion**: Added `AdbPrefsStore` (with an in-process `StateFlow` for immediate UI refresh on ADB broadcast), `AdbPrefsSyncReceiver` (`ACTION_SYNC_ADB_PREFS`), HTTP sync on `ON_RESUME` and before triggering PC ADB backup (with `withLanAutoRediscovery`), `homescreen` progress phase formatting in `formatPcAdbProgress`, and a Material 3 `Checkbox` row with `haptics.snap()` placed directly beneath the **Start PC ADB Backup** button across all 8 locales.

## 4. Files Created or Modified
- `server/internal/adb/client.go`: Added `CompanionPrefsConfig`, `ReadCompanionPrefs`, and `PushCompanionPrefs`.
- `server/internal/api/server.go`: Added `prefsMu` and registered `GET`/`PUT /api/v1/adb/prefs`.
- `server/internal/api/adb_handlers.go`: Updated `adbBackupStartReq.CaptureHomescreen` to `*bool` with synced prefs fallback; implemented `serverPrefsPath`, `readServerPrefs`, `writeServerPrefs`, `syncPrefsBetweenServerAndDevice`, `handleADBPrefsGet`, and `handleADBPrefsPut`.
- `server/internal/api/sse.go`: Emitted initial `adb_prefs` event on SSE connect when persisted server prefs exist.
- `server/internal/api/adb_prefs_test.go` (Created): Added unit tests covering `GET`/`PUT /api/v1/adb/prefs`, ADB LWW sync, SSE emission, and `POST /api/v1/adb/backup` fallback vs. explicit `false` override.
- `web/src/lib/api.ts`: Added `fetchADBPrefs`, `pushADBPrefs`, `ADBPrefsEvent` SSE dispatch, and explicit boolean serialization for `capture_homescreen` in `startADBBackup`.
- `web/src/App.tsx`: Wired `onADBPrefs` SSE updates into `VaultStage`.
- `web/src/components/VaultStage.tsx`: Added timestamped prefs storage, legacy migration, two-way sync on connect/SSE/toggle/backup, and pre-backup sync.
- `server/internal/webui/dist/*`: Rebuilt embedded Web UI production bundle (`npm run build`).
- `android/app/src/main/kotlin/com/droidshadow/companion/data/AdbPrefsStore.kt` (Created): External-files JSON persistence and live update flow for `adb_prefs.json`.
- `android/app/src/main/kotlin/com/droidshadow/companion/AdbPrefsSyncReceiver.kt` (Created): Broadcast receiver for `ACTION_SYNC_ADB_PREFS`.
- `android/app/src/main/AndroidManifest.xml`: Registered `AdbPrefsSyncReceiver`.
- `android/app/src/main/kotlin/com/droidshadow/companion/model/BackupModels.kt`: Added `AdbPrefsResp`, `AdbPrefsPutReq`, and `captureHomescreen` on `TriggerPcAdbBackupReq`.
- `android/app/src/main/kotlin/com/droidshadow/companion/net/DroidShadowClient.kt`: Added `fetchAdbPrefs`, `pushAdbPrefs`, and `captureHomescreen` parameter in `triggerPcAdbBackup`.
- `android/app/src/main/kotlin/com/droidshadow/companion/ui/MainViewModel.kt`: Added `captureHomescreen` state, live `AdbPrefsStore.updates` collection, `syncAdbPrefsWithServer`, `setCaptureHomescreen`, pre-trigger prefs sync, and `homescreen` phase progress formatting.
- `android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt`: Added `ON_RESUME` prefs sync and placed the **Capture homescreen layout** checkbox row directly below the **Start PC ADB Backup** button.
- `android/app/src/main/res/values*/strings.xml` (all 8 locales): Added `capture_homescreen_label`, `capture_homescreen_hint`, and `pc_adb_progress_homescreen`.
- `android/app/src/test/kotlin/com/droidshadow/companion/BackupModelsTest.kt`: Added serialization tests for `AdbPrefsResp`, `AdbPrefsPutReq`, and `TriggerPcAdbBackupReq.captureHomescreen`.
- `android/app/src/test/kotlin/com/droidshadow/companion/data/AdbPrefsStoreTest.kt` (Created): Added timestamp LWW persistence unit tests.
- `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `README.md`: Synced specifications for `/api/v1/adb/prefs`, `adb_prefs.json`, SSE `adb_prefs`, and the Companion UI toggle.
- Version bump to `0.1.2 (003)` (`versionCode = 5`, `CFBundleVersion = 003`): Updated `android/app/build.gradle.kts`, `android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt`, `server/internal/api/server.go`, `web/src/App.tsx`, and `scripts/build_macos_app.sh`.

## 5. Verification & Testing Results
- `cd server && go test ./...`: PASS (all packages including new `TestHandleADBPrefsTwoWaySyncAndSSE` and `TestHandleADBBackupPrefsFallbackAndExplicitOverride`).
- `cd server && go build ./cmd/droidshadow`: PASS (embedded Web UI builds cleanly).
- `cd web && npm run build`: PASS (`tsc --noEmit && vite build`, updated `server/internal/webui/dist`).
- `cd android && ./gradlew testDebugUnitTest assembleDebug`: PASS (all unit tests including `BackupModelsTest` and `AdbPrefsStoreTest`, plus full debug APK build).

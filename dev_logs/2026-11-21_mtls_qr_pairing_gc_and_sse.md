# Dev Log: Incremental Baseline Fix, SSE Stream, Contacts Export, Vault GC, and QR mTLS + WorkManager Sync

- **Timestamp**: 2026-11-21T16:23:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Following the initial V1 Android Companion App and Web UI Wi-Fi ADB pairing release, several core usability, reliability, and roadmap gaps remained:
1. Switching between USB ADB and Wi-Fi ADB changed the transport `serial`, breaking `resolveBaseline` matching and causing unchanged files to be re-streamed.
2. Web UI lacked Recent Vaults shortcut removal, multi-locale coverage beyond `en`/`zh-Hans`, locale-appropriate CJK typography, and real-time Server-Sent Events (SSE) push.
3. Companion-only personal data syncs created standalone 0-file snapshots in the timeline, `StructuredViewer` had React Hook ordering / stale-state / truncation issues, and contacts could not be exported as `.vcf` / `.csv`.
4. Long-lived vaults lacked snapshot deletion, retention pruning, and pack compaction (GC).
5. Companion background scheduling (`WorkManager`) and zero-trust LAN QR-code mTLS pairing were still pending on the roadmap.

## Technical Decisions Made
- **Stable Incremental ADB Baseline & Vault Gate UX (`3c85b97`)**:
  - Updated `adb.Client.GetDeviceInfo` (`server/internal/adb/client.go`) to read `ro.serialno` / `ro.boot.serialno` and updated `resolveBaseline` (`server/internal/adb/backup.go`) to match snapshots by stable hardware serial (with mDNS serial fallback), preventing duplicate transfers across USB and Wi-Fi ADB.
  - Added `DELETE /api/v1/vault/recent` (`VaultManager.RemoveRecentRepo`) so users can remove Recent Vaults shortcuts from `app.json` without deleting disk repositories.
  - Expanded Web UI i18n to 8 locales (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`) with browser-language auto-detection defaulting to `en`, and added `:lang(...)`-aware CJK font stacks (`05d4cdb`).
- **SSE Event Stream & One-Click Companion Sync (`2855651`, `c5a6306`)**:
  - Added `GET /api/v1/events` (`server/internal/api/sse.go`) with `sseHub` broadcasting `adb_backup`, `adb_devices`, and `snapshot_committed`, replacing 450ms/4000ms polling in `web/src/App.tsx` via `fetch()` + `ReadableStream`.
  - Added `POST /api/v1/adb/sync-companion` (`adb.Client.IsPackageInstalled`, `TriggerCompanionSync` via `ACTION_SYNC_NOW`) and `singleTop` Intent handling in `android/.../MainActivity.kt` & `MainViewModel.kt`.
  - Updated `Session.Commit` (`server/internal/api/session.go`) so structured-only Companion syncs merge into the latest existing snapshot instead of creating 0-file snapshots.
  - Fixed `StructuredViewer.tsx` hook ordering, `(snapshotId, kind)` payload scoping, safe `formatEpochMs`, incremental vertical scrolling (`+200` on scroll), and dynamic `apkBanner` translation keys.
- **Full Contacts Extraction, Modal View & `.vcf`/`.csv` Export (`cdc7ee7`, `0af5932`)**:
  - Extended `ContactRecord` and `ContentExtractor.extractContacts` in `android/` to capture `title`, `nickname`, `addresses`, `websites`, and `events` alongside `organization` and `note`.
  - Added a clickable `<dialog>` contact detail modal in `StructuredViewer.tsx` and client-side vCard 3.0 (`.vcf`) + UTF-8 BOM `.csv` export (`web/src/lib/contactsExport.ts`).
- **Vault Garbage Collection & Pack Compaction (`c0c5d0b`)**:
  - Added `DeleteSnapshot`, `PruneSnapshots`, and mark-and-sweep `GC` (`server/internal/repo/gc.go`) with `ChunkIndex.All` / atomic `ReplaceAll` (`server/internal/repo/index.go`), copying live `"DSCK"` frames verbatim without re-encryption.
  - Exposed `DELETE /api/v1/snapshots/{id}`, `POST /api/v1/vault/gc`, CLI `driodshadow gc`, and Web UI controls in `SnapshotTimeline.tsx` & `DiagnosticsPanel.tsx`.
- **QR-Code mTLS Pairing & WorkManager Background Sync (Current Working Tree)**:
  - Created `server/internal/tlsauth/tlsauth.go` using Go stdlib to manage a persistent ECDSA P-256 CA, SAN-aware LAN server cert, 5-minute single-use pairing tokens (`driodshadow://pair?...`), client X.509 certificate signing, and device revocation (`paired_devices.json`).
  - Added `POST /api/v1/pair/start`, `POST /api/v1/pair/exchange`, `GET /api/v1/pair/devices`, `DELETE /api/v1/pair/devices/{id}` (`server/internal/api/pair.go`), enforced client cert verification in `withAuth` for TLS requests, and added `--tls-addr` (default `0.0.0.0:8766`) in `server/cmd/driodshadow/main.go`.
  - Integrated `qrcode` in `SetupGuideModal.tsx` (`mTLS QR` tab) and `VaultStage.tsx`.
  - Added `MTLSStore.kt`, `BackgroundSyncWorker.kt`, `SyncScheduler.kt`, `androidx.work:work-runtime-ktx` (`2.10.0`), and `com.journeyapps:zxing-android-embedded` (`4.3.0`) in `android/` for QR/deep-link pairing, CA SHA-256 pinning, and periodic unmetered Wi-Fi (+ optional charging) background sync.

## Files Created or Modified
- `server/internal/tlsauth/tlsauth.go`, `server/internal/tlsauth/tlsauth_test.go` (Created)
- `server/internal/api/pair.go`, `server/internal/api/pair_test.go` (Created)
- `server/internal/repo/gc.go`, `server/internal/repo/gc_test.go` (Created, committed in `c0c5d0b`)
- `server/internal/api/sse.go` (Created, committed in `2855651`)
- `web/src/lib/contactsExport.ts` (Created, committed in `0af5932`)
- `web/src/i18n/{es,fr,ja,ko,zh-HK,zh-TW}.json` (Created, committed in `3c85b97`)
- `server/cmd/driodshadow/main.go`, `server/internal/api/server.go` (Modified)
- `web/package.json`, `web/package-lock.json`, `web/src/lib/api.ts`, `web/src/components/SetupGuideModal.tsx`, `web/src/components/VaultStage.tsx`, `web/src/i18n/*.json` (Modified)
- `server/internal/webui/dist/*` (Rebuilt embedded assets)
- `android/gradle/libs.versions.toml`, `android/app/build.gradle.kts`, `android/app/src/main/AndroidManifest.xml` (Modified)
- `android/app/src/main/kotlin/com/driodshadow/companion/net/MTLSStore.kt` (Created)
- `android/app/src/main/kotlin/com/driodshadow/companion/sync/{BackgroundSyncWorker,SyncScheduler}.kt` (Created)
- `android/app/src/main/kotlin/com/driodshadow/companion/{MainActivity.kt,model/BackupModels.kt,net/DriodShadowClient.kt,ui/MainViewModel.kt}` & `res/values*/strings.xml` (Modified)
- `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `README.md` (Modified)
- `dev_logs/2026-11-21_mtls_qr_pairing_gc_and_sse.md` (Created)

## Verification & Testing Results
- **Locale Parity Check**: All 8 `web/src/i18n/*.json` files match 292 keys cleanly.
- **Web UI Build**: `cd web && npm run build` (`tsc --noEmit && vite build`) exited 0.
- **Android Debug APK**: `cd android && JAVA_HOME=/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home ./gradlew assembleDebug` exited 0 (`BUILD SUCCESSFUL`).
- **Go Full Test Suite**: `cd server && go test -count=1 ./...` passed across all 8 packages (`adb`, `api`, `chunker`, `crypto`, `launcher`, `repo`, `tlsauth`, `webui`).

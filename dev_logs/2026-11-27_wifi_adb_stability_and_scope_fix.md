# Wi-Fi ADB Transport Stability, Framed Streaming, and Unified Excludes Scope Sync

- **Timestamp**: 2026-11-27T00:25:00+08:00
- **Author / Agent**: DriodShadow Multi-Agent Swarm (`server-adb`, `server-api`, `web-ui`, `android-app`, `verifier`)

## Context & Motivation

Multiple end-to-end reliability issues affected Wi-Fi ADB backups, cross-transport incremental baselines, exclude rule synchronization, and server shutdown:

1. **Corrupted `exec-out cat` Streams & Hung TCP Reads**: `OpenRemoteFile` streamed raw `adb exec-out cat -- <path>`, causing `cat` stderr text on permission/missing-file errors to contaminate chunk streams and leave orphan blobs or abort pools on non-fatal per-file errors, while half-open wireless ADB sockets could hang indefinitely.
2. **Slow Device Scanning Under Excluded Directories**: `ScanRemoteFiles` walked excluded directory trees (e.g., `Android/data`, `.thumbnails`, caches) on the phone before filtering in Go.
3. **Wi-Fi ADB Saturation & Transient Drops**: Wireless ADB shared the USB default `Concurrency: 4` without automatic backoff/reconnect, causing frequent socket stalls on OEM Wi-Fi stacks (e.g., ColorOS).
4. **Orphaned Baselines & `HardwareSerial` Fallback**: Transient `GetDeviceInfo` failures on `host:port` wireless endpoints fell back to ephemeral `IP:port` device IDs, while `resolveBaseline` stopped at a newer `protocol-v1` wireless snapshot and lost the underlying `adb` snapshot's `Android/data` and `Android/obb` baseline (or failed model matching when `displayModel` differed from `ro.product.model`).
5. **Dual-Transport Collisions, Stale Probe Chatter & SSE Shutdown Hangs**: `resolveAutoBackupSerial` could fail or pick stale `host:port` over mDNS TLS-connect when both existed; idle wireless polling ran `ProbeDevice` + `9x getprop` every 3s; `httpSrv.Shutdown` waited indefinitely on open `GET /api/v1/events` SSE streams.
6. **Exclude Rule Drift & Companion UX Fragility**: Server `data/excludes.json` was not reliably seeded/synced over HTTP/mTLS when no ADB device was attached or when Companion/Web UI modified excludes; `adb reverse` intents overwrote saved LAN settings in Companion; `MTLSStore` rebuilt `SSLContext`/`KeyStore` on every HTTP call; and PC ADB status polling in Companion failed immediately on a single transient Wi-Fi drop or OEM screen-off lock.

## Technical Decisions Made

- **Framed `exec-out` Stream & Idle Watchdog (`server/internal/adb/client.go`)**:
  - Replaced raw `cat` in `OpenRemoteFile` / `OpenRemoteFileWithTimeout` with a POSIX `sh` / Android `mksh` subshell check `( : <"$1" ) 2>&1` before emitting `__DS_OK__\n` or `__DS_ERR__:%s\n` (draining up to 512 bytes for non-fatal per-file errors prior to `PutStream`). Using a subshell ensures `mksh` redirection errors (e.g. `Permission denied` on `Android/data` WAL/SHM files) exit only the inner subshell so `$err` captures the message instead of aborting `sh`.
  - Added `isPerFileRemoteOpenError` (`permission denied`, `no such file`, `operation not permitted`, `is a directory`, `can't open`) so unframed per-file open errors return a non-fatal error without wrapping `io.ErrUnexpectedEOF` (preventing `isFatalADBDisconnectErr` from aborting the backup), while abrupt transport EOF before header still wraps `io.ErrUnexpectedEOF`.
  - Added `idleTimeoutReader` (`30s` default for wireless, `60s` for USB, overridable via `BackupOptions.IdleTimeout`).
- **Device-Side `find -prune` Compilation (`server/internal/adb/client.go`)**:
  - Added `buildFindPruneClauses` in `ScanRemoteFiles` emitting `-path` (patterns with `/`) and `-name` (single-segment patterns) joined with `-o` inside `\( ... \) -prune -o -type f -print0`, retaining Go-side `matchesAnyExclude` as defense-in-depth.
- **Wireless ADB Concurrency, Retry & Layered Baseline (`server/internal/adb/backup.go`)**:
  - Defaulted wireless `BackupDevice` runs to `Concurrency=1`, `MaxRetries=3`, `IdleTimeout=30s` (USB: `4`, `1`, `60s`), and `RetryBaseDelay=2s`.
  - Added `streamRemoteFileWithRetry` and `ensureWirelessTransportReady` to backoff exponentially (`base << attempt`) and reconnect via `ProbeDevice` / `Connect` (`host:port`) or `DiscoverMDNS` (mDNS) before falling back to an `incomplete` snapshot.
  - Retried `GetDeviceInfo` up to 2 times on `host:port` wireless serials and returned an error when `opts.DeviceID == ""` instead of creating orphaned `IP:port` baselines.
  - Updated `sameDeviceModel` and `resolveBaseline` to match both `displayModel` and raw `devInfo.Model`, and layer `baseADB` -> `baseComplete` (`protocol-v1`) -> `newerIncomplete` (oldest-to-newest).
- **SSE Shutdown, mDNS Preference, Reduced Probe Chatter & Authoritative Excludes (`server/internal/api/`, `server/cmd/driodshadow/main.go`)**:
  - Added idempotent `Server.CloseSSE()` (closing `sseStop`, `hub.closeAll()`, and awaiting `sseWG.Wait()`) called in `Server.Close()` and before `tlsSrv.Shutdown` / `httpSrv.Shutdown` in `serveWithConfig`.
  - Updated `resolveAutoBackupSerial` to probe single wireless devices (`2.5s`), probe multi-candidate `ready` devices in parallel (`3s`), and prefer mDNS TLS-connect (`_adb-tls-connect._tcp`) over `host:port` when `HardwareSerial` matches.
  - Reduced idle `startADBDeviceWatcher` cadence from `3s` to `8s` (`defaultZombieHideThreshold=4`, ~32s) and cached `wifiInfo` so verified wireless endpoints only run lightweight `ProbeDevice`.
  - Updated `handleADBBackupStart`, `handleADBExcludesGet`, and `handleADBExcludesPut` to treat `data/excludes.json` as authoritative fallback and allow mTLS clients to read/write excludes even without an attached ADB device.
- **Web UI Server-First Excludes Sync (`web/src/components/VaultStage.tsx`, `web/src/lib/api.ts`, `web/src/i18n/*.json`)**:
  - Added `excludesPushSeqRef` ordering guard, `excludesSyncError` banner (`stage.excludesSyncFailed` across all 8 locales), server-authoritative adoption in `syncExcludesWithDevice`, and `startingBackup` double-click guard.
- **Android Companion Resilience & Exclude Sync (`android/app/src/main/`)**:
  - Cached `MTLSConfig` under `configLock` in `MTLSStore.kt` (invalidated in `savePairing` / `clear`).
  - Scoped `adb reverse` intent URL/token overrides ephemerally in `MainViewModel.kt` instead of mutating saved LAN settings.
  - Added `AdbExcludesResp`, `AdbExcludesPutReq`, and `TriggerPcAdbBackupReq` in `BackupModels.kt` and `fetchAdbExcludes` / `pushAdbExcludes` / updated `triggerPcAdbBackup` in `DriodShadowClient.kt`, synced by timestamp in `MainViewModel.kt`.
  - Changed PC ADB status polling to `2000ms` with up to 10 consecutive error retries (`2s`..`5s` backoff) showing `pc_adb_reconnecting` across all 8 `strings.xml` locales, added `refreshPcAdbStatusIfRunning()` + `ON_RESUME` sync in `MainActivity.kt`, and toggled `FLAG_KEEP_SCREEN_ON` during active backups.

## Files Created or Modified

- `server/internal/adb/client.go`, `server/internal/adb/backup.go`, `server/internal/adb/adb_test.go`
- `server/internal/api/server.go`, `server/internal/api/adb_handlers.go`, `server/internal/api/sse.go`, `server/internal/api/sse_test.go`, `server/internal/api/adb_wifi_test.go`, `server/internal/api/server_test.go`
- `server/cmd/driodshadow/main.go`
- `web/src/components/VaultStage.tsx`, `web/src/lib/api.ts`, `web/src/i18n/{en,es,fr,ja,ko,zh-HK,zh-Hans,zh-TW}.json`
- `server/internal/webui/dist/` (rebuilt embedded production assets)
- `android/app/src/main/kotlin/com/driodshadow/companion/{MainActivity.kt,model/BackupModels.kt,net/DriodShadowClient.kt,net/MTLSStore.kt,ui/MainViewModel.kt}`
- `android/app/src/test/kotlin/com/driodshadow/companion/BackupModelsTest.kt`
- `android/app/src/main/res/values{,-es,-fr,-ja,-ko,-zh-rCN,-zh-rHK,-zh-rTW}/strings.xml`
- `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`
- `dev_logs/2026-11-27_wifi_adb_stability_and_scope_fix.md`

## Verification & Testing Results

- **Cross-Module Contract & i18n Validation**:
  - Verified `BackupModels.kt` (`TriggerPcAdbBackupReq`, `AdbExcludesPutReq`, `AdbExcludesResp`) and `DriodShadowClient.kt` JSON field names match `server/internal/api/adb_handlers.go` (`adbBackupStartReq`, `adbExcludesPutReq`, `GET`/`PUT /api/v1/adb/excludes`).
  - Validated all 8 `web/src/i18n/*.json` files via Python `json.load` with `stage.excludesSyncFailed` present.
  - Validated all 8 `android/app/src/main/res/values*/strings.xml` files via Python `xml.etree.ElementTree` with `pc_adb_reconnecting` containing `%1$d` and `%2$d`.
  - Verified Android imports (`androidx.lifecycle.compose.LocalLifecycleOwner`, `LifecycleEventObserver`, `kotlinx.serialization`) against `android/gradle/libs.versions.toml` (`androidxLifecycle = "2.10.0"`, `kotlinxSerializationJson = "1.8.1"`) and `android/app/build.gradle.kts`.
- **Web UI Production Build (`cd web && npm run build`)**:
  - `tsc --noEmit && vite build` passed (`106` modules transformed, embedded output written to `server/internal/webui/dist/` in `477ms`).
- **Go Server Test Suite (`cd server && go test -v ./internal/adb/... && go test ./...`)**:
  - `driodshadow/server/internal/adb`: `21/21` tests passed (`3.073s`), including `TestOpenRemoteFileFramingWatchdogAndNoOrphanChunks`, `TestOpenRemoteFileRawMkshPermissionDeniedSkippedCleanly`, `TestScanRemoteFilesPruneCommand`, `TestWirelessBackupDefaultConcurrencyAndRetryRecovery`, `TestLayeredBaselineADBAndProtocolV1WithModelMatching`, and `TestWirelessHostPortGetDeviceInfoRetryAndFailCleanly`.
  - Full `go test ./...`: all packages passed (`internal/adb` `2.832s`, `internal/api` `2.331s`; unchanged packages `chunker`, `crypto`, `launcher`, `repo`, `tlsauth`, `webui` cached after prior `1.452s` run).
- **Android Companion APK & Unit Tests (`cd android && JAVA_HOME=/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home ./gradlew testDebugUnitTest assembleDebug`)**:
  - `BUILD SUCCESSFUL in 12s`: unit tests (`testDebugUnitTest`) passed and emitted updated `android/app/build/outputs/apk/debug/DriodShadow-v0.3.1-debug.apk`.
- **macOS App Bundle (`./scripts/build_macos_app.sh --skip-web`)**:
  - Compiled `build/DriodShadow.app` cleanly (Go binary + Swift menu bar host + AppIcon + newly built Companion APK).

# 2026-12-30: ADB Scan EOF Sentinel, Wireless Companion Failover & Bidirectional `adb reverse` Reconnect

## Context
Investigation of a real-world wireless ADB backup (`20261230T161933Z-364134f6`) revealed two reliability bugs and a follow-up resilience gap for unpaired wireless users:
1. **Silent scan truncation polluting incremental baselines**: The previous wireless snapshot (`20261229T141512Z-9962d368`) dropped 6,385 files mid-walk through `DCIM/Camera` (losing `.estrongs`, `Documents`, `Sync`, `Tencent`, etc.) during wireless ADB instability. Because `ScanRemoteFiles` had no end-of-scan sentinel and ignored non-zero exit errors whenever stdout was non-empty (and suppressed error warnings whenever `Android/data` `Permission denied` stderr lines were present), the truncated scan was committed as a complete snapshot (`incomplete: false`), forcing the next run to re-pull 6,332 unchanged files (6,849 total, 27.4 min over Wi-Fi ADB).
2. **`upload contacts` 60s timeout over stalled wireless `adb reverse`**: After finishing a wireless ADB backup, `handleADBBackup` ignored `ReversePort` errors and unconditionally launched Companion with `--ei server_port 8765`, pinning `overrideBaseUrl = "http://127.0.0.1:8765"` over the fragile wireless `adb reverse` tunnel instead of paired direct LAN mTLS (`:8766`). When the wireless ADB transport went unresponsive, `POST /structured/contacts` (267 KB) stalled past `DroidShadowClient.readTimeout = 60000` and aborted personal data sync without failing over.
3. **Unpaired `adb reverse` disconnect resilience**: Even without LAN mTLS pairing, `HttpURLConnection` Keep-Alive socket reuse over `adb reverse`, lack of same-transport backoff retries on Android, and absence of PC-side `adb reverse` auto-healing left personal data sync/restore vulnerable to transient wireless ADB stalls.

## Key Changes
- **EOF-Sentinel ADB Remote Scan (`server/internal/adb/client.go`)**:
  - Appended `; rc=$?; printf '__DS_SCAN_EOF__:%d\n' "$rc"; exit "$rc"` to `ScanRemoteFiles`.
  - Failed closed immediately on `isFatalADBDisconnectErr` (including stderr diagnostics) even when stdout is non-empty, on missing/malformed `__DS_SCAN_EOF__:<rc>` sentinel, and on remote signal death (`rc >= 128`), returning wrapped `io.ErrUnexpectedEOF` so `scanRemoteFilesWithRetry` retries/reconnects instead of committing truncated snapshots.
  - Preserved benign partial scans (`rc` in `{0, 1, 123}` with sentinel present) while surfacing unexpected exit codes as explicit warnings even when `Permission denied` warnings already exist.
- **Wireless Companion LAN Preference & PC `adb reverse` Auto-Heal (`server/internal/adb/backup.go`, `client.go`, `server/internal/api/adb_handlers.go`, `server.go`, `sse.go`)**:
  - Exported `adb.EnsureWirelessTransportReady`; added `prepareWirelessReverseSerial` (probes wireless transport first to avoid unnecessary disconnect churn on healthy links, healing only if unresponsive) before setting up `adb reverse` and triggering Companion.
  - Updated `TriggerCompanionSync` and `TriggerCompanionRestore` to emit `--ez prefer_lan true` on wireless ADB serials and omit `--ei server_port` whenever `port <= 0`; checked `ReversePort` errors in `handleADBBackup`, `handleADBSyncCompanion`, and `handleADBRestoreCompanion`.
  - Added bounded `startReverseTunnelWatchdog` (`5s` tick, `10s` stall threshold, `3m` max lifetime) that ignores stale prior-session `"committed"` state, exits on new commit / competing ADB backup, restore, or drill jobs / vault lock / ADB restart / `Server.Close` (tracked via `reverseWatchdogWG`), and auto-heals wireless ADB + re-applies `adb reverse` if stalled.
- **Android Bidirectional Reconnect, Loopback Hygiene & 8-Locale UI (`android/`)**:
  - Added `TransportFailover` and `TransportRouter` (`android/.../net/TransportFailover.kt`): orders locally pinned LAN mTLS (`:8766`) ahead of loopback on `prefer_lan=true` (and vice versa on USB), fails over across transports with mDNS rediscovery, performs bounded exponential backoff retries (`2s -> 4s -> 8s`) for single-transport/unpaired recovery, and implements `commitWithConflictRecovery` (`409 Conflict` recovery on retry only, strictly matching `snap.deviceId == devId` and `snap.id != baselineId`).
  - Added `HttpStatusException`, loopback `Connection: close` (`isLoopbackUrl`) to prevent stale Keep-Alive reuse over `adb reverse`, and omitted `Authorization: Bearer` headers on mTLS `https://` requests in `DroidShadowClient.kt`; added `deviceId` to `SnapshotSummary` (`BackupModels.kt`); expanded `LanDiscovery.isConnectionFailure` for `EOFException`/`SocketException`/tunnel reset errors.
  - Wired `prefer_lan` in `MainActivity.kt` and `TransportRouter` + `sync_progress_reconnecting` progress updates in `MainViewModel.kt`; added `sync_progress_reconnecting` across all 8 `android/app/src/main/res/values*/strings.xml` locales.
- **Living Spec & ADR Sync**: Updated `docs/PROTOCOL.md`, `docs/SECURITY_BOUNDARIES.md`, `docs/ROADMAP.md` (added Stage 1.6 Hybrid Wireless Transport), `key_decisions/transport_and_adb.md`, `key_decisions/INDEX.md`, and bumped release version SSOT files to `v0.3.2` (Android `versionCode = 10`).

## Files Touched
- `server/internal/adb/backup.go`
- `server/internal/adb/client.go`
- `server/internal/adb/adb_test.go`
- `server/internal/adb/homescreen_test.go`
- `server/internal/api/adb_handlers.go`
- `server/internal/api/server.go`
- `server/internal/api/sse.go`
- `server/internal/api/adb_prefs_test.go`
- `server/internal/api/restore_test.go`
- `server/internal/api/server_test.go`
- `server/internal/api/sse_test.go`
- `server/internal/mcp/server.go`
- `server/internal/mcp/server_test.go`
- `web/package.json`, `web/package-lock.json`, `web/src/App.tsx`, `server/internal/webui/dist/*`
- `android/app/build.gradle.kts`
- `android/app/src/main/kotlin/com/droidshadow/companion/model/BackupModels.kt`
- `android/app/src/main/kotlin/com/droidshadow/companion/net/TransportFailover.kt`
- `android/app/src/main/kotlin/com/droidshadow/companion/net/LanDiscovery.kt`
- `android/app/src/main/kotlin/com/droidshadow/companion/net/DroidShadowClient.kt`
- `android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt`
- `android/app/src/main/kotlin/com/droidshadow/companion/ui/MainViewModel.kt`
- `android/app/src/main/res/values*/strings.xml` (all 8 locales)
- `android/app/src/test/kotlin/com/droidshadow/companion/net/TransportFailoverTest.kt`
- `scripts/build_macos_app.sh`
- `docs/PROTOCOL.md`
- `docs/SECURITY_BOUNDARIES.md`
- `docs/ROADMAP.md`
- `key_decisions/transport_and_adb.md`
- `key_decisions/INDEX.md`

## Verification
- `cd web && npm run typecheck && npm run build` — PASS
- `cd server && go test -count=1 ./...` — PASS (all 10 packages)
- `cd server && go test -race ./internal/repo ./internal/api ./internal/adb ./internal/tlsauth ./internal/mcp ./internal/launcher` — PASS
- `cd server && go build -o /dev/null ./cmd/droidshadow` — PASS
- `cd android && ./gradlew testDebugUnitTest` — PASS
- Android 8-locale `strings.xml` key parity check — PASS (170 keys across all 8 locales)

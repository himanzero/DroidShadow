# Wireless ADB File Pull & Direct Host:Port Preference

- **Timestamp**: 2026-12-01 01:10 +08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Live diagnostics on a wireless ADB session (`192.168.5.205:39393`) revealed two underlying causes of frequent mid-backup disconnects and stalls:
1. **Dual-transport contention & mDNS preference**: `resolveAutoBackupSerial` and `ensureWirelessTransportReady` preferred `._adb-tls-connect._tcp` over `IP:Port`, even though the mDNS auto-connector handle churned (`transport_id` > 1000) and timed out while the direct `IP:Port` endpoint responded in <1s. Additionally, when `IP:Port` failed due to dynamic port rotation, `ensureWirelessTransportReady` returned early without falling back to `DiscoverMDNS`.
2. **`adb exec-out` stdout stalls on large files**: Streaming files over wireless ADB TLS via `OpenRemoteFileWithTimeout` (`adb exec-out sh -c '... cat ...'`) stalled for 30s on larger files (e.g. `.apk`), whereas `adb pull` (ADB sync protocol) transfers chunked frames reliably.

## Technical Decisions Made
- **Prefer direct `host:port` over mDNS (`server/internal/api/adb_handlers.go`, `server/internal/adb/backup.go`)**:
  - Updated `resolveAutoBackupSerial` to prefer `adb.IsHostPortSerial` when both `host:port` and `._adb-tls-connect._tcp` transports are alive for the same hardware serial.
  - Updated `ensureWirelessTransportReady` to prefer `matchedAddr` (`host:port`) after `adb connect` succeeds, and to fall through to `DiscoverMDNS` if an existing `host:port` endpoint fails `ProbeDevice` (handling dynamic port rotation).
- **Wireless `adb pull` with temp-file growth watchdog (`server/internal/adb/client.go`, `server/internal/adb/backup.go`)**:
  - Added `PullRemoteFileWithTimeout` using `adb pull` into a per-file temporary directory (`os.MkdirTemp`) and polling `os.Stat` growth as an idle watchdog so large files do not hit false timeouts while stalled transfers abort promptly.
  - Added `"does not exist"` to `isPerFileRemoteOpenError` so missing/permission-denied files under `adb pull` remain non-fatal skippable errors.
  - Updated `streamSingleRemoteFile` to use `PullRemoteFileWithTimeout` when `IsWirelessSerial(serial)` is true, keeping zero-temp-disk `OpenRemoteFileWithTimeout` for USB.

## Files Created or Modified
- `server/internal/adb/client.go`: Added `PullRemoteFileWithTimeout`, `tempFileReadCloser`, and `"does not exist"` in `isPerFileRemoteOpenError`.
- `server/internal/adb/backup.go`: Switched wireless `streamSingleRemoteFile` to `PullRemoteFileWithTimeout`; updated `ensureWirelessTransportReady` to prefer `host:port` and fall through to mDNS on rotated ports.
- `server/internal/api/adb_handlers.go`: Updated `resolveAutoBackupSerial` to prefer `host:port` over `._adb-tls-connect._tcp`.
- `server/internal/adb/adb_test.go`: Added `pull` handling to `mockRunner` plus `TestPullRemoteFileWithTimeoutGrowthAndIdleWatchdog` and `TestEnsureWirelessTransportReadyPrefersHostPort`.
- `server/internal/api/sse_test.go`: Updated `multiWifiSamePhoneRunner` and `TestHandleADBBackupResolvesSamePhoneMultipleWifiTransports` for `host:port` preference and `pull`.
- `dev_logs/2026-12-01_wireless_adb_pull_and_hostport.md`: Added this engineering log.

## Verification & Testing Results
- `cd server && go test ./internal/adb/... ./internal/api/...`: All tests passed (`ok droidshadow/server/internal/adb`, `ok droidshadow/server/internal/api`).

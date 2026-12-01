# Wireless ADB Reconnect Force-Disconnect & Fallback Fix

- **Timestamp**: 2026-12-01 08:16 +08:00
- **Author / Agent**: Antigravity

## Context & Motivation
During an overnight wireless ADB backup over `192.168.5.205:39393`, `adb pull` timed out after 30s on a tiny 22.8 KB file (`Nearx_BUSINESS_2_CONFIG@1885`) after the phone's wireless debugging port rotated (`39393 -> 39123`) and left `192.168.5.205:39393` as a half-open TCP transport inside `adb server`.

In `ensureWirelessTransportReady`:
1. Calling `adb connect` on a half-open `host:port` transport without disconnecting first returned `"already connected"` as a no-op, leaving all 3 retries stuck on the same dead TCP socket.
2. `ProbeDevice`, `Connect`, and `DiscoverMDNS` inherited the unbounded `poolCtx` with no per-operation timeout.
3. If `DiscoverMDNS` temporarily returned no `connect` service while an online `._adb-tls-connect._tcp` transport for the same `hwSerial` was already present in `adb devices`, reconnect did not fall back to it.

## Technical Decisions Made
- Added `wirelessReconnectOpTimeout = 5 * time.Second` in `server/internal/adb/backup.go` and wrapped every `Disconnect`, `Connect`, `ProbeDevice`, `DiscoverMDNS`, and `ListDevices` call inside `ensureWirelessTransportReady` with a short bounded child context.
- For `host:port` serials entering `ensureWirelessTransportReady`, force-called `adb disconnect <serial>` before `adb connect` + `ProbeDevice` so stale half-open TCP sockets are torn down instead of no-oping on `"already connected"`.
- Added a final fallback checking `ListDevices` for an online `adb-<hwSerial>-*._adb-tls-connect._tcp` transport when both `host:port` reconnect and `DiscoverMDNS` fail.

## Files Created or Modified
- `server/internal/adb/backup.go`: Hardened `ensureWirelessTransportReady` with 5s per-op timeouts, `host:port` force-disconnect before reconnect, and online mDNS fallback.
- `server/internal/adb/adb_test.go`: Recorded `disconnectCalls` in `mockRunner` and expanded `TestEnsureWirelessTransportReadyPrefersHostPort` to assert force-disconnect on port rotation and `ListDevices` mDNS fallback.
- `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `README.md`, `key_decisions/transport_and_adb.md`: Synced specs and ADR Decision 6 for wireless `adb pull`, `host:port` preference, force-disconnect reconnects, homescreen capture hardening, and retry UI telemetry.
- `dev_logs/2026-12-01_wireless_reconnect_force_reset.md`: Added this engineering log.

## Verification & Testing Results
- `cd server && go test ./internal/adb/... ./internal/api/...`: Passed (`ok droidshadow/server/internal/adb`, `ok droidshadow/server/internal/api`).

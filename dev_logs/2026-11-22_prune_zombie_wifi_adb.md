# Active Probing & Auto-Cleanup of Zombie Wi-Fi ADB Connections

- **Timestamp**: 2026-11-22T23:20:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

When Android devices sleep, switch Wi-Fi, or toggle Wireless Debugging without sending TCP FIN/RST packets, legacy `adb connect <host>:<port>` entries remain listed as `device` in `adb devices`. These half-open zombie connections block subsequent `adb install` or `adb backup` commands until timeout (`signal: killed`).

## Technical Decisions Made

- **ADB Probe & Host:Port Detection (`server/internal/adb/client.go`)**:
  - Added `IsHostPortSerial` to identify explicit `host:port` endpoints (distinct from mDNS `._tcp` serials) that can be cleanly removed via `adb disconnect <host:port>`.
  - Added `Client.ProbeDevice` executing `adb -s <serial> shell echo ok` with a short timeout.
- **Periodic Background Pruning (`server/internal/api/sse.go`, `server.go`)**:
  - Added `pruneStaleWirelessADB(ctx, failThreshold)` to skip active backup/restore jobs, immediately disconnect `offline` `host:port` endpoints, and probe `device` `host:port` endpoints (2s timeout). After consecutive probe failures (2 failures in the 3s SSE device watcher, or 1 failure in the 30s background watcher), it runs `adb disconnect <host:port>` automatically.

## Files Created or Modified

- `server/internal/adb/client.go`
- `server/internal/api/server.go`
- `server/internal/api/sse.go`
- `server/internal/api/sse_test.go`
- `dev_logs/2026-11-22_prune_zombie_wifi_adb.md`

## Verification & Testing Results

- Added `TestPruneStaleWirelessADB` in `server/internal/api/sse_test.go` verifying threshold-based disconnection of zombie `host:port` endpoints without affecting mDNS or USB devices.
- `cd server && go test ./...`: all Go packages passed.

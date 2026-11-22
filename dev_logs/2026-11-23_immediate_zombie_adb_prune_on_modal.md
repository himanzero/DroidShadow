# Immediate Zombie Wi-Fi ADB Pruning on Device Listing & Pairing Modal

- **Timestamp**: 2026-11-23T00:19:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

Previously, zombie `host:port` Wi-Fi ADB cleanup only ran inside background SSE/watchdog tickers (waiting 6–30s). When opening the Wireless Debugging pairing modal (`SetupGuideModal.tsx`) or polling `GET /api/v1/adb/devices` and `GET /api/v1/adb/mdns`, unresponsive `host:port` entries could still stall `GetDeviceInfo` up to the 10s HTTP timeout and appear in the device list.

## Technical Decisions Made

- **Per-Device 2s Probe & Immediate Eviction (`server/internal/api/adb_handlers.go`)**:
  - Updated `currentADBDevicesPayload` to immediately `adb disconnect` and skip `offline` `host:port` endpoints when no backup/restore job is running, and to wrap `GetDeviceInfo` in a dedicated 2-second timeout—disconnecting and excluding any unresponsive `host:port` endpoint on the spot.
  - Updated `handleADBMDNS` (`GET /api/v1/adb/mdns`) to run `pruneStaleWirelessADB(pruneCtx, 1)` immediately before returning mDNS services when the pairing modal opens or refreshes.

## Files Created or Modified

- `server/internal/api/adb_handlers.go`
- `server/internal/api/sse_test.go`
- `dev_logs/2026-11-23_immediate_zombie_adb_prune_on_modal.md`

## Verification & Testing Results

- Extended `TestPruneStaleWirelessADB` in `server/internal/api/sse_test.go` to verify `currentADBDevicesPayload` excludes unresponsive `host:port` endpoints immediately.
- `cd server && go test ./internal/api/...`: passed.

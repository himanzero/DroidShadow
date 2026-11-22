# Non-Invasive Zombie Wi-Fi ADB Hiding (8x3s Probes) & mDNS Reachability Filter

- **Timestamp**: 2026-11-23T00:55:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

1. Actively calling `adb disconnect` on short probe timeouts (1–2 failures at 2s) could prematurely drop legitimate Wi-Fi ADB connections during brief wireless latency or device wakeups. Since the OS/ADB stack eventually reclaims dead sockets, the app should never issue `adb disconnect` automatically—instead, it should simply hide unreachable zombie `host:port` endpoints from the UI after 8 consecutive failed 3-second probes (`24s`).
2. `GET /api/v1/adb/mdns` also needed an 800ms TCP reachability filter to hide expired Bonjour/mDNS cache entries without disconnecting active transports.

## Technical Decisions Made

- **Display-Only Zombie Hiding (`server/internal/api/sse.go`, `adb_handlers.go`)**:
  - Replaced `pruneStaleWirelessADB` with `probeStaleWirelessADB(ctx, 8)` inside the 3-second `startADBDeviceWatcher` loop. It never calls `adb disconnect`; it only increments `staleWifiFails[serial]` on failure and clears it immediately on success.
  - Once `staleWifiFails[serial] >= 8`, `isZombieWifiHidden(serial)` hides the endpoint from `currentADBDevicesPayload` until it responds again or disappears from `adb devices`.
  - Removed the 2s `GetDeviceInfo` auto-disconnect from `currentADBDevicesPayload` and the 1-strike prune from `handleADBMDNS`.
- **800ms Concurrent TCP Probe for mDNS (`server/internal/api/adb_handlers.go`, `server.go`)**:
  - Added `filterReachableMDNS` and `checkTCPReachable` (`800ms` dial timeout) in `handleADBMDNS` to omit expired Bonjour ports.
- **Wi-Fi Modal mDNS 5s Silent Auto-Polling & Connected Endpoint Fallback (`web/src/components/SetupGuideModal.tsx`, `VaultStage.tsx`, `web/src/i18n/*.json`)**:
  - Added a 5-second silent polling interval (`scanMDNS(true)`) with an in-flight ref guard while `open && brand === 'wifi' && adbAvailable`, so newly advertised `_adb-tls-connect._tcp` / `_adb-tls-pairing._tcp` services appear automatically without button flicker.
  - Passed `connectedWifiDevices` from `VaultStage.tsx` to `SetupGuideModal.tsx`; when `mdnsServices` is empty (e.g., Android stopped broadcasting mDNS after leaving the Wireless Debugging screen) while wireless ADB is already online, the modal displays those active wireless endpoints instead of a misleading empty-state message.
  - Added `guide.wifiMdnsConnectedHint` and `guide.wifiMdnsConnectedBadge` across all 8 UI locales (`en`, `es`, `fr`, `ja`, `ko`, `zh-Hans`, `zh-HK`, `zh-TW`) and rebuilt embedded `server/internal/webui/dist/`.

## Files Created or Modified

- `server/internal/api/adb_handlers.go`
- `server/internal/api/server.go`
- `server/internal/api/sse.go`
- `server/internal/api/sse_test.go`
- `server/internal/api/adb_wifi_test.go`
- `web/src/components/SetupGuideModal.tsx`
- `web/src/components/VaultStage.tsx`
- `web/src/i18n/{en,es,fr,ja,ko,zh-HK,zh-Hans,zh-TW}.json`
- `server/internal/webui/dist/*`
- `dev_logs/2026-11-23_mdns_tcp_reachability_filter.md`

## Verification & Testing Results

- Updated `TestHideUnreachableZombieWirelessADB` (`sse_test.go`) verifying zero `adb disconnect` calls and hiding only after 8 consecutive failed probes.
- Added `TestHandleADBMDNSFiltersUnreachableCache` (`adb_wifi_test.go`).
- `cd web && npm run build`: `tsc --noEmit && vite build` succeeded (106 modules transformed, built in 489ms).
- `cd server && go test ./...`: all Go packages passed.

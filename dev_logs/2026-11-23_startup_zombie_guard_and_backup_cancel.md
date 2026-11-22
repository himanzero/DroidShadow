# Startup Unverified Zombie Guard & ADB Backup Cancellation

- **Timestamp**: 2026-11-23T01:12:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

1. On server startup, `staleWifiFails[serial]` started at `0`, so dead/zombie wireless ADB endpoints were still returned by `currentADBDevicesPayload` (with `state: "device"` and empty `android_version`) for the first `24s` (`8 * 3s`) until 8 failed probes accumulated. That caused both the main stage ("Incremental Pull" enabled) and the Wi-Fi pairing modal ("Connected" chip) to treat a startup zombie as online.
2. In addition, `probeStaleWirelessADB` only tracked `host:port` serials (`adb.IsHostPortSerial`), skipping `._adb-tls-connect._tcp` wireless serials.
3. Finally, there was no `POST /api/v1/adb/backup/cancel` endpoint or UI Cancel button, so a backup stuck in the `/sdcard` scan phase on an unresponsive transport could not be aborted by the user.

## Technical Decisions Made

- **Startup Unverified Wireless Guard & Full Wireless Coverage (`server/internal/api/server.go`, `sse.go`, `adb_handlers.go`)**:
  - Added `wifiVerified map[string]bool` on `Server` (protected by `staleWifiMu`) to distinguish endpoints that have never responded since startup/appearance from previously healthy endpoints experiencing brief Wi-Fi hiccups.
  - Expanded `probeStaleWirelessADB` and `isZombieWifiHidden` to cover all wireless endpoints (`d.Transport == "wifi" || adb.IsWirelessSerial(d.Serial)`), including `._adb-tls-connect._tcp`.
  - In `currentADBDevicesPayload`, if a wireless endpoint is unverified (`!s.isWifiVerified(serial)`) and `GetDeviceInfo` fails (or its state is not `"device"`), it is omitted immediately instead of appearing with an empty `android_version`. Once verified healthy (`GetDeviceInfo` or `ProbeDevice` succeeds), the `8 * 3s` (`24s`) grace period applies before hiding.
- **ADB Backup Cancellation (`server/internal/api/server.go`, `adb_handlers.go`, `web/src/lib/api.ts`, `VaultStage.tsx`, `web/src/i18n/*.json`)**:
  - Registered `POST /api/v1/adb/backup/cancel` (`handleADBBackupCancel`), which transitions `adbState.Phase` to `"canceling"` and invokes `s.adbCancel()`.
  - Added `cancelADBBackup()` in `web/src/lib/api.ts` and a Cancel button inside the running backup progress bar in `VaultStage.tsx`, with i18n strings across all 8 locales.

## Files Created or Modified

- `server/internal/api/server.go`
- `server/internal/api/sse.go`
- `server/internal/api/adb_handlers.go`
- `server/internal/api/sse_test.go`
- `web/src/lib/api.ts`
- `web/src/components/VaultStage.tsx`
- `web/src/i18n/{en,es,fr,ja,ko,zh-HK,zh-Hans,zh-TW}.json`
- `server/internal/webui/dist/*`
- `dev_logs/2026-11-23_startup_zombie_guard_and_backup_cancel.md`

## Verification & Testing Results

- Added `TestUnverifiedZombieWirelessHiddenOnStartup` and `TestHandleADBBackupCancel` in `server/internal/api/sse_test.go`.
- `cd web && npm run build`: `tsc --noEmit && vite build` succeeded (106 modules, built in 476ms).
- `cd server && go test ./...`: all Go packages passed (`internal/api` 16.146s, `internal/webui` 1.606s).

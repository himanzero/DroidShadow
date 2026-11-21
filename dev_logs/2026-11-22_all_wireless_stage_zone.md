# Dev Log: Dedicated All-Wireless Backup (`mTLS`) Stage Zone & Spec Sync

- **Timestamp**: 2026-11-22T00:12:00+08:00
- **Author / Agent**: Antigravity

## 1. Context & Motivation
- After scanning the `driodshadow://pair?...` QR code inside the Android Companion app, pairing and `testConnection()` succeeded on the phone, yet returning to the PC Web UI main stage (`VaultStage.tsx`) still showed only `No USB ADB device detected` because `VaultStage` only polled/streamed ADB devices and hid paired mTLS devices inside `SetupGuideModal`.
- Users also needed a clear product boundary between **USB / Wi-Fi ADB** (PC-initiated file backup & APK installation) and **All-Wireless Backup (`mTLS`)** (phone-initiated / `WorkManager` background sync without cables or Developer Options).

## 2. Technical Decisions Made
- **Dedicated Wireless Stage Zone (`.vault-wireless-zone`)**: Separated the `mTLS` QR pairing entry out of `.vault-stage-footer` (ADB action bar) into its own dedicated status row in `VaultStage.tsx`.
- **Automatic Paired-Device Refresh**: `VaultStage` fetches `fetchPairedDevices()` on mount, on `latestSnapshot?.id` change, and whenever `SetupGuideModal` closes (`!guideOpen`), surfacing paired device chips (`device_name || device_id`), enabled/disabled listener state, and direct `Pair Wireless` / `Wireless Devices` actions.
- **Documentation Sync**: Updated `docs/ARCHITECTURE.md` and `README.md` to document the dedicated All-Wireless Backup (`mTLS`) stage zone and added the Android FastCDC + BLAKE3 file-backup milestone to the roadmap backlog.

## 3. Files Created or Modified
- `web/src/components/VaultStage.tsx`
- `web/src/styles/editorial.css`
- `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`
- `server/internal/webui/dist/` (rebuilt embedded Web UI bundle)
- `docs/ARCHITECTURE.md`
- `README.md`
- `dev_logs/2026-11-22_all_wireless_stage_zone.md`

## 4. Verification & Testing Results
- `cd web && npm run build` (`tsc --noEmit && vite build`): Passed with 0 errors (105 modules transformed, embedded bundle updated in `server/internal/webui/dist/`).

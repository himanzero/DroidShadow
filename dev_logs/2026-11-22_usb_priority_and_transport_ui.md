# ADB USB Priority & Transport-Aware Web UI

## 1. Timestamp & Author / Agent

- **Timestamp**: 2026-11-22 10:18 (UTC+8)
- **Author / Agents**: DriodShadow Swarm (`server-web-sse`)

---

## 2. Context & Motivation

When a phone had both a USB cable connected and a Wi-Fi ADB (`host:port` or `_adb-tls-connect._tcp`) session active:
1. `adb.ResolveDevice(ctx, "")` failed with a `multiple devices attached; specify --serial` ambiguity error instead of automatically preferring the faster, more reliable USB transport.
2. When connected solely over Wi-Fi ADB, `VaultStage.tsx` still displayed `"USB Ready"` / `"USB Incremental Backup"` / `"USB ADB"` labels and USB icons because `ADBDeviceView` did not distinguish `"usb"` vs. `"wifi"` transports.

---

## 3. Technical Decisions Made

1. **Transport Classification & USB Priority (`server/internal/adb/client.go`, `server/internal/api/adb_handlers.go`)**:
   - Added `Transport string` (`"usb"` | `"wifi"`) to `adb.Device` and `api.ADBDeviceView`.
   - Added `IsWirelessSerial(serial string) bool` detecting mDNS (`._tcp`), `net.SplitHostPort` `host:port`, and colon-delimited TCP endpoints.
   - Populated `d.Transport` in `ListDevices` and stably sorted `"usb"` devices ahead of `"wifi"` devices.
   - Updated `ResolveDevice(ctx, "")` to automatically select the single `"usb"` ready device when `len(ready) > 1` and all other ready devices are `"wifi"`, while preserving the `--serial` ambiguity error when `>= 2` USB devices or `>= 2` Wi-Fi devices (with 0 USB) are attached.
2. **Transport-Aware Web UI (`web/src/lib/api.ts`, `web/src/components/VaultStage.tsx`, `web/src/i18n/*.json`)**:
   - Added `transport?: 'usb' | 'wifi'` to `ADBDeviceView`.
   - Selected `readyDevice` and `unauthDevice` preferring USB over Wi-Fi.
   - Distinguished `"usb"` vs. `"wifi"` in the device status pill (`WifiIcon` + `stage.deviceConnectedWifi` / `stage.deviceUnauthorizedWifi`), primary backup button (`WifiIcon` + `stage.backupNowWifi`), and active sync subtitle (`stage.subtitleSyncingWifi`).
   - Added all 4 new keys to all 8 locale files (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`) with zero hardcoded strings.

---

## 4. Files Created or Modified

### Go Server (`server/`)
- **Modified**:
  - `server/internal/adb/client.go`
  - `server/internal/adb/adb_test.go`
  - `server/internal/api/adb_handlers.go`
  - `server/internal/webui/dist/` (rebuilt embedded Web UI assets)

### Web UI (`web/`)
- **Modified**:
  - `web/src/lib/api.ts`
  - `web/src/components/VaultStage.tsx`
  - `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`

### Dev Logs (`dev_logs/`)
- **Created**:
  - `dev_logs/2026-11-22_usb_priority_and_transport_ui.md`

---

## 5. Verification & Testing Results

- `cd web && npm run build` (`tsc --noEmit && vite build`): **0 errors**, built in 515ms, updated `server/internal/webui/dist/`.
- `cd server && go test -count=1 ./...`: **All 8 packages PASS**, including the new `TestListAndResolveDevicesPreferUSB` covering `IsWirelessSerial`, USB-before-Wi-Fi ordering in `ListDevices`, single-USB auto-selection over Wi-Fi in `ResolveDevice`, and `--serial` ambiguity preservation for multi-USB / multi-Wi-Fi scenarios.

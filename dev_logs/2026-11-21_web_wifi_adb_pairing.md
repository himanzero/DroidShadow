# Dev Log: In-UI Wi-Fi ADB Pairing, Connect & mDNS Discovery

- **Timestamp**: 2026-11-21T14:06:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
While DriodShadow's ADB engine could already back up Android 11+ Wireless Debugging devices after manual `adb pair` / `adb connect` commands in Terminal, users wanted built-in Web UI support with LAN auto-discovery so wireless pairing and connection require zero terminal commands.

## Technical Decisions Made
- **Go ADB Wrapper (`server/internal/adb/client.go`)**:
  - Added `validateHostPort` (using `net.SplitHostPort`, port `1..65535` check, rejecting whitespace or leading `-` flag injection) and `validatePairingCode`.
  - Added `Pair`, `Connect`, `Disconnect`, and `DiscoverMDNS` (`adb mdns services` parser classifying `pair` vs `connect` roles).
  - Accounted for `adb connect` returning exit status `0` on refused/failed connections by checking combined output for `"connected to"` vs failure keywords.
- **HTTP API (`server/internal/api/adb_handlers.go`, `server/internal/api/server.go`)**:
  - Added `GET /api/v1/adb/mdns`, `POST /api/v1/adb/pair`, `POST /api/v1/adb/connect`, and `POST /api/v1/adb/disconnect`.
- **Web UI (`web/src/components/SetupGuideModal.tsx`, `VaultStage.tsx`, `App.tsx`, `lib/api.ts`, `i18n/`, `editorial.css`)**:
  - Added a secondary **Wi-Fi ADB** button in `VaultStage` opening `SetupGuideModal` on a dedicated `wifi` tab.
  - Added LAN mDNS auto-scan + clickable discovered service chips, Step 1 Pair form (`IP:Port` + 6-digit code, auto-prefilling IP prefix into Step 2 and refreshing mDNS), and Step 2 Connect form with immediate `onDeviceConnected` refresh.
  - Updated `en.json` and `zh-Hans.json` (241 keys each, 100% parity) and updated `README.md`.

## Files Created or Modified
- `server/internal/adb/client.go`, `server/internal/adb/adb_test.go` (Modified)
- `server/internal/api/server.go`, `server/internal/api/adb_handlers.go` (Modified)
- `server/internal/api/adb_wifi_test.go` (Created)
- `web/src/lib/api.ts`, `web/src/App.tsx`, `web/src/components/VaultStage.tsx`, `web/src/components/SetupGuideModal.tsx`, `web/src/styles/editorial.css` (Modified)
- `web/src/i18n/en.json`, `web/src/i18n/zh-Hans.json` (Modified)
- `server/internal/webui/dist/*` (Rebuilt embedded assets)
- `README.md` (Modified)
- `dev_logs/2026-11-21_web_wifi_adb_pairing.md` (Created)

## Verification & Testing Results
- Web i18n parity check: 241 keys in both `en.json` and `zh-Hans.json`, 100% parity.
- `cd web && npm run typecheck && npm run build`: Passed cleanly (`index-BfQbr-Y-.css`, `index-DN73Jr3o.js`).
- `cd server && go vet ./... && go test -count=1 -race ./...`: All 7 Go packages passed with zero race warnings.

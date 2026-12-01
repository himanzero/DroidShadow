# Add Restart ADB Server Endpoint and UI Action

- **Timestamp**: 2026-12-01 08:42 +08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Long-running local `adb` server daemons can accumulate stale wireless transports or stalled mDNS state, requiring a manual `adb kill-server && adb start-server` from the terminal. Exposing a guarded UI button lets users reset the ADB daemon directly from the Web UI.

## Technical Decisions Made
- Added `POST /api/v1/adb/restart-server` (`handleADBRestartServer`) in `server/internal/api/server.go` and `adb_handlers.go`:
  - Rejects with `409 Conflict` (`backup_running` / `restore_running`) while an active ADB backup or restore job is running.
  - Invokes `client.RestartServer(ctx)` with a 15s timeout, clears cached stale Wi-Fi probe state (`pruneStaleWifiState(nil)`), refreshes device status, and broadcasts an updated `adb_devices` SSE event.
- Exposed **Restart ADB Server** in both `DiagnosticsPanel.tsx` (beside **Re-detect ADB**) and `SetupGuideModal.tsx` (in the Wi-Fi ADB section beside **Scan LAN**, automatically re-scanning mDNS afterwards), synced across all 8 i18n locales.

## Files Created or Modified
- `server/internal/api/server.go`, `adb_handlers.go`, `adb_wifi_test.go`: Added `POST /api/v1/adb/restart-server` and `TestHandleADBRestartServer`.
- `web/src/lib/api.ts`, `web/src/components/DiagnosticsPanel.tsx`, `web/src/components/SetupGuideModal.tsx`: Added `restartADBServer()` and UI buttons with loading/success/error states.
- `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`: Added `adbEnv.restartBtn`, `adbEnv.restartingBtn`, and `adbEnv.restartSucceeded`.
- `server/internal/webui/dist/`: Rebuilt embedded Web UI bundle.
- `server/internal/api/server.go`, `web/package.json`, `web/src/App.tsx`, `scripts/build_macos_app.sh`: Bumped PC server/web/macOS app version to `0.1.2 (001)`.
- `docs/PROTOCOL.md`, `docs/ARCHITECTURE.md`: Documented `POST /api/v1/adb/restart-server` and Diagnostics UI action.
- `dev_logs/2026-12-01_restart_adb_server_ui.md`: Added this engineering log.

## Verification & Testing Results
- `cd server && go test ./internal/api/...`: Passed (including `TestHandleADBRestartServer`).
- `cd web && npm run build`: Passed (`tsc --noEmit && vite build`).

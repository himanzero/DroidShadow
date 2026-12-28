# 2026-12-28 — Wi-Fi ADB Connect Diagnostics & Host Key Rotation Awareness

## Context
When Android 11+ Wireless Debugging rejects a client TLS certificate (`SSLV3_ALERT_CERTIFICATE_UNKNOWN` — e.g., after `~/.android/adbkey` is regenerated or phone debugging authorizations expire/are revoked), `adb connect <ip:port>` only returns a generic `failed to connect to <ip:port>` message even though TCP is reachable. Likewise, when Wireless Debugging is toggled off or its randomized port changes, users lacked actionable guidance to locate the main Wireless Debugging port vs. the temporary pairing popup port.

## Key Changes
1. **Server-side Connect Failure Diagnosis (`server/internal/api/adb_wifi_diag.go`, `adb_handlers.go`)**:
   - On `POST /api/v1/adb/connect` failure, runs a fast TCP dial probe (`1.5s`) plus optional recent ADB daemon log inspection (`SSLV3_ALERT_CERTIFICATE_UNKNOWN`) to classify failures into `pairing_required`, `port_refused`, or `network_unreachable`.
   - Enriches `502` responses with `code` and `details` (`address`, `tcp_reachable`, `tls_cert_rejected`, `pairing_address` from mDNS for `pairing_required`, and `suggested_address` from mDNS for `port_refused`).
2. **Proactive Host `adbkey.pub` Fingerprint Tracking (`server/internal/api/adb_wifi_diag.go`, `adb_handlers.go`)**:
   - Persists the SHA-256 fingerprint of the host's `adbkey.pub` in `data/adb_wifi_state.json`.
   - First observation records the baseline quietly; subsequent key changes surface `adb_key_changed: true` in `GET /api/v1/adb/mdns` until cleared by a successful `pair` or `connect`.
3. **Actionable Web UI Diagnostic Cards & Auto-Reconnect (`web/src/components/SetupGuideModal.tsx`, `web/src/lib/api.ts`, `web/src/styles/editorial.css`)**:
   - Surfaces proactive key-change warning banner with quick jump to pairing.
   - Renders tailored diagnostic cards for `pairing_required` (reassures IP/port are reachable, one-click **Go Re-pair** pre-filling IP/mDNS pairing port, auto-reconnecting to the original target right after pairing succeeds, plus USB fallback hint), `port_refused` (one-click switch to discovered mDNS port, or concise 3-step phone port-finding guide + rescan), and `network_unreachable` (3-item LAN/VPN/macOS Local Network checklist + rescan), with collapsible raw technical details.
   - Localized all 24 new keys across all 8 locales (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`).
4. **Android Companion Swipe Tab Navigation (`android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt`)**:
   - Replaced static `when (selectedTab)` content switching with Compose `HorizontalPager` (`beyondViewportPageCount = 1`), giving each of the 3 tabs (`Backup`, `Restore`, `Settings`) independent `verticalScroll` state.
   - Wired `HapticEngine.snap()` to manual swipe page settlement while keeping `HapticEngine.tap()` + smooth animated scroll on tab taps and non-blocking tab switching for incoming ADB/QR intents.
5. **MCP Error Details Forwarding & Full Spec/README Audit (`server/internal/mcp/`, `docs/`, `key_decisions/`, `README*.md`)**:
   - Extended MCP `DaemonClient` (`APIError.Details`) and `wrapDaemonErr` so `droidshadow_wifi_adb` preserves structured diagnostic `details` (`pairing_address`, `suggested_address`, `tcp_reachable`) on connect failures.
   - Synced `docs/{ARCHITECTURE,PROTOCOL,SECURITY_BOUNDARIES,ROADMAP}.md`, `key_decisions/{INDEX,transport_and_adb,web_ui_and_i18n,storage_and_fastcdc}.md`, and all 4 localized READMEs (`10` palettes + explicit `繁體中文 (香港 / 台灣)` enumeration).

## Files Touched
- `server/internal/api/adb_wifi_diag.go`
- `server/internal/api/adb_handlers.go`
- `server/internal/api/server.go`
- `server/internal/api/adb_wifi_test.go`
- `server/internal/mcp/client.go`
- `server/internal/mcp/tools.go`
- `server/internal/mcp/server_test.go`
- `web/src/lib/api.ts`
- `web/src/components/SetupGuideModal.tsx`
- `web/src/styles/editorial.css`
- `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`
- `android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt`
- `docs/{ARCHITECTURE,PROTOCOL,SECURITY_BOUNDARIES,ROADMAP}.md`
- `key_decisions/{INDEX,transport_and_adb,web_ui_and_i18n,storage_and_fastcdc}.md`
- `README.md`, `README.zh-CN.md`, `README.ja.md`, `README.fr.md`

## Verification
- `cd web && npm run build` (TypeScript typecheck + Vite embedded bundle to `server/internal/webui/dist/`)
- `cd server && go test -race ./internal/repo ./internal/api ./internal/adb ./internal/tlsauth ./internal/mcp ./internal/launcher && go test ./...`
- `cd server && go build ./cmd/droidshadow`
- `cd android && ./gradlew testDebugUnitTest` + signed `DroidShadow-v0.3.1-release.apk`
- `./scripts/build_macos_app.sh --skip-web` (bundling signed `DroidShadow-v0.3.1-release.apk`)
- Verified 8-locale parity (Web 720 keys, Android 169 keys) and spec doc line budgets.

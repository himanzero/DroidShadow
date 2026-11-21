# Dev Log: Native macOS Menu Bar Host & Cross-Platform Graceful Shutdown

- **Timestamp**: 2026-11-21T00:28:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Provide an intuitive macOS Menu Bar UI (Style 1: Menu Bar Agent + Browser Web UI, matching Ollama/Tailscale ergonomics) so users can check vault/USB status, open the dashboard or vault folder, inspect logs, and cleanly quit the `LSUIElement` background app, paired with a cross-platform Web UI Quit button for desktop mode.

## Technical Decisions Made
- **Opt-In Graceful Shutdown API (`server/internal/api/server.go`, `cmd/driodshadow/main.go`)**:
  - Added `WithShutdownFunc` and `POST /api/v1/system/shutdown` (returning `403 shutdown_disabled` when disabled, `409 backup_running` during active USB backups, and invoking `cancelRun()` cleanly after flushing `200 OK`).
  - Added `can_shutdown` boolean to `/api/v1/health` (bumped version to `0.3.1`).
  - Added `desktop --no-open`, `serve --allow-shutdown`, and machine-readable `READY_URL=...` stdout line for parent desktop hosts.
- **Cross-Platform Web UI Quit Flow (`web/`)**:
  - Added `PowerIcon`, bilingual `header.quitServer` / `quit.*` strings (`en.json`, `zh-Hans.json`), `shutdownServer()`, native `<dialog>` confirmation modal, active-backup guard, polling halt, and a serene "DriodShadow Stopped" card.
- **Pure-Swift macOS Menu Bar Host (`macos/DriodShadowMenuBar.swift`, `scripts/build_macos_app.sh`)**:
  - Built a zero-dependency `AppKit` menu bar host compiled via `swiftc` (`-swift-version 5 -parse-as-library`), featuring bilingual Chinese/English localization, single-instance protection, `driodshadow-bin` lifecycle & log management (`~/Library/Logs/DriodShadow.log`), on-open live status refresh (`menuWillOpen`), Finder/Log shortcuts, and active-backup quit confirmation.

## Files Created or Modified
- `macos/DriodShadowMenuBar.swift` (Created)
- `scripts/build_macos_app.sh` (Modified - compiles Swift Menu Bar host + Go binary into `DriodShadow.app`)
- `server/internal/api/server.go`, `server/internal/api/vault_test.go`
- `server/cmd/driodshadow/main.go`
- `web/src/App.tsx`, `web/src/components/Icons.tsx`, `web/src/lib/api.ts`, `web/src/i18n/en.json`, `web/src/i18n/zh-Hans.json`
- `server/internal/webui/dist/*`
- `key_decisions/web_ui_and_i18n.md`, `dev_logs/2026-11-21_macos_menubar_and_graceful_quit.md`, `README.md`

## Verification & Testing Results
- `npm run typecheck && npm run build`: Passed cleanly (`291.56 kB` JS / `88.41 kB` gzip).
- `go vet ./...` & `go test -count=1 -race -v ./...`: All tests passed across all 7 Go packages (`adb`, `api` incl. `TestSystemShutdownEndpoint`, `chunker`, `crypto`, `launcher`, `repo`, `webui`).
- Live `desktop --no-open` smoke test: Verified `READY_URL=`, `"can_shutdown":true`, and clean exit code `0` on `POST /api/v1/system/shutdown`.
- macOS `.app` bundle smoke test: Compiled both Swift `DriodShadow` and Go `driodshadow-bin` arm64 Mach-O binaries, passed `plutil -lint` and `codesign --verify --deep --strict`; temporary smoke directories removed afterward.

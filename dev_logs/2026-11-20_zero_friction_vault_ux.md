# Dev Log: Zero-Friction Desktop UX (Web Vault Setup/Unlock, Auto-Browser & macOS .app)

- **Timestamp**: 2026-11-20T23:56:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Eliminate mandatory CLI flags, environment variables, manual `init`, and manual URL entry by allowing `driodshadow` to launch with zero arguments, automatically open the browser, guide first-time vault creation or passphrase unlocking inside the Web UI, and package as a double-clickable macOS `.app`.

## Technical Decisions Made
- **Vault Lifecycle Manager (`server/internal/api/vault.go`, `server.go`, `adb_handlers.go`)**:
  - Added `VaultManager` persisting `last_repo_path` and `recent_repos` in `app.json` (`os.UserConfigDir()/DriodShadow/app.json`), defaulting to `~/DriodShadowVault`.
  - Protected repository-dependent endpoints with `requireRepo()` (`423 Locked` / `vault_locked`), prevented vault switching/locking while an ADB backup is active (`409 Conflict`), and exposed `/api/v1/vault/{status,inspect,init,unlock,lock}`.
- **Desktop Launcher & Zero-Arg Entry (`server/internal/launcher/launcher.go`, `cmd/driodshadow/main.go`)**:
  - Implemented cross-platform `OpenBrowser`, `IsHealthyInstance` single-instance detection, and `ListenWithFallback` (`+1..+20` + ephemeral port).
  - Running `driodshadow` with no arguments (or `desktop`) automatically starts the UI server and opens the browser; `serve` also makes `--repo` and password optional while staying 100% backward compatible when both are provided.
- **Web UI Setup/Unlock Gate & USB Auto-Detection (`web/src/components/VaultGate.tsx`, `App.tsx`)**:
  - Added `VaultGate` supporting debounced path inspection, recent vault quick-select chips, create-new vs. unlock-existing toggling, passphrase confirmation, header Lock button, and 4-second visibility-aware ADB device polling.
- **macOS `.app` Bundle Script (`scripts/build_macos_app.sh`)**:
  - Added one-step packager producing `build/DriodShadow.app` (`LSUIElement=true`, Homebrew `PATH` injection for `adb`, `~/Library/Logs/DriodShadow.log`).

## Files Created or Modified
- `.gitignore` (Added `/build/`)
- `server/internal/api/vault.go`, `server/internal/api/vault_test.go`, `server/internal/api/server.go`, `server/internal/api/adb_handlers.go`
- `server/internal/launcher/launcher.go`, `server/internal/launcher/launcher_test.go`
- `server/cmd/driodshadow/main.go`
- `web/src/i18n/en.json`, `web/src/i18n/zh-Hans.json`, `web/src/lib/api.ts`, `web/src/components/Icons.tsx`, `web/src/components/VaultGate.tsx`, `web/src/App.tsx`
- `server/internal/webui/dist/*`
- `scripts/build_macos_app.sh`
- `key_decisions/web_ui_and_i18n.md`, `dev_logs/2026-11-20_zero_friction_vault_ux.md`, `README.md`

## Verification & Testing Results
- `npm run typecheck && npm run build`: Passed cleanly (`tsc --noEmit` + `vite build`, 287.87 kB JS / 87.60 kB gzip).
- `go vet ./...` & `go test -count=1 -race -v ./...`: All tests passed across all 7 packages (`adb`, `api`, `chunker`, `crypto`, `launcher`, `repo`, `webui`), including `TestVaultLifecycleAPI`, `TestListenWithFallback`, and `TestIsHealthyInstanceAndBrowserURL`.
- Live zero-arg `serve` smoke test (isolated `HOME`): Verified `uninitialized` -> `423 Locked` -> HTTP `init` -> `200` snapshots -> HTTP `lock` -> `400 invalid_password` -> HTTP `unlock`.
- macOS bundle smoke test (`scripts/build_macos_app.sh --skip-web`): Passed `plutil -lint` on `Info.plist`, `bash -n` on launcher, and executable checks; temporary smoke files removed afterward.

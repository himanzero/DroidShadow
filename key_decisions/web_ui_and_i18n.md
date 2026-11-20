# Key Decisions: Embedded Dopamine Web UI and i18n

## Decision 1: Embedded Single-Binary Web UI via Go `embed.FS`
- **Status**: Accepted
- **Context**: DriodShadow targets zero-dependency single-binary distribution across macOS, Windows, and Linux. Users launching `driodshadow serve` should get an immediate management dashboard in their browser without running Node.js or installing external frontend files.
- **Decision Outcome**:
  - Build the React + TypeScript + Vite SPA directly into `server/internal/webui/dist/`.
  - Embed `all:dist` via Go `embed.FS` in `server/internal/webui/webui.go` and mount it at `/` alongside `/api/` inside `driodshadow serve` (with `--no-ui` to run API-only).
  - Serve hashed `/assets/*` with `Cache-Control: public, max-age=31536000, immutable`, `index.html` with `Cache-Control: no-cache`, extensionless SPA routes falling back to `index.html`, and missing asset paths returning `404`.
- **Alternatives Considered & Why Rejected**:
  - *Separate Vite/Node server in production*: Breaks single-binary deployment and introduces runtime dependencies.
  - *Server-rendered HTML templates*: Harder to deliver rich client-side file tree exploration, live ADB polling, and tactile motion transitions cleanly.
- **Consequences**: Single compiled Go binary (~zero extra runtime files) with ~85 KiB gzipped JS + ~4 KiB gzipped CSS footprint; keeping compiled assets under `server/internal/webui/dist/` enables `go build` / `go test` without requiring Node.js.

## Decision 2: "Quiet Luxury" Dopamine Aesthetics & Accessible Motion
- **Status**: Accepted
- **Context**: Backup dashboards often feel sterile or anxiety-inducing. Adapting `SleepControl` v2.1.0's "Quiet Luxury" dopamine micro-interactions makes vault inspection and incremental syncing engaging while maintaining editorial restraint.
- **Decision Outcome**:
  - **Dual Palettes**: Warm Alabaster (`#F5F1E8` / `#1A1917` / `#E59A3C`) and Obsidian Velvet (`#111216` / `#F2EFE9` / `#F0A94E`), initialized inline in `index.html` before first paint to eliminate theme flash.
  - **Circular Iris Theme Transition**: Uses `document.startViewTransition` + `420ms` radial `clip-path` animation expanding from pointer coordinates `(clientX, clientY)` with automatic fallback on unsupported browsers or `prefers-reduced-motion: reduce`.
  - **Compositor-Safe Tactile Primitives**: `28ms`-staggered Bento reveal, restrained `±1.8°` 3D tilt + 45° specular silk sheen, squash-and-rebound emblem + halo pulse, `LiquidDot` ripple indicators, and native top-layer `<dialog>` modals with `@starting-style` / `allow-discrete` transitions. All ambient/spatial animations opt in inside `@media (prefers-reduced-motion: no-preference)`.
- **Consequences**: Tactile, responsive interface across desktop and mobile browsers without layout thrashing or ignoring reduced-motion accessibility preferences.

## Decision 3: Structured JSON i18n with English Fallback & Sandboxed Inline Preview
- **Status**: Accepted
- **Context**: UI copy must never be hardcoded in components, and decrypting arbitrary user-backed-up files inline in the browser requires strict content-type and origin isolation.
- **Decision Outcome**:
  - Maintain strict key parity between `web/src/i18n/en.json` (fallback) and `web/src/i18n/zh-Hans.json` via `I18nProvider` + `useI18n()`.
  - Serve `?inline=1` file previews from `/api/v1/snapshots/{id}/file` with extension-aware MIME types, `X-Content-Type-Options: nosniff`, and `Content-Security-Policy: default-src 'none'; sandbox`.
- **Consequences**: Clean instant runtime language switching (`简` / `EN`) and safe inline preview of photos, videos, audio, PDFs, and text/JSON snapshots.

## Decision 4: Zero-Friction Web Vault Lifecycle & macOS `.app` Launcher
- **Status**: Accepted
- **Context**: Requiring users to memorize CLI flags, pass `DRIODSHADOW_PASSWORD`, run `init` beforehand, and manually open a browser URL creates unnecessary onboarding friction.
- **Decision Outcome**:
  - Introduce `VaultManager` (`server/internal/api/vault.go`) persisting `last_repo_path` and `recent_repos` in `app.json` under `os.UserConfigDir()/DriodShadow/`, defaulting first-time users to `~/DriodShadowVault`.
  - Expose `/api/v1/vault/status`, `/inspect`, `/init`, `/unlock`, and `/lock` endpoints while returning `423 Locked` (`vault_locked`) on protected data routes and `400` (`invalid_password`) on wrong vault passphrases (keeping `401` strictly for `--token` Bearer auth).
  - Running `driodshadow` with zero arguments (or `desktop`) checks for an existing healthy instance on `127.0.0.1:8765`, binds with port fallback (`+1..+20`), and automatically launches the default OS browser.
  - Provide `scripts/build_macos_app.sh` to package a double-clickable `DriodShadow.app` bundle (`LSUIElement=true`) with Homebrew/local `PATH` wiring so Finder-launched instances detect `adb` cleanly.
- **Consequences**: Users can double-click `DriodShadow.app` or run `./driodshadow` with zero arguments, set up or unlock a vault directly in the browser, switch/lock vaults dynamically, and see USB phones light up automatically via visibility-aware polling.

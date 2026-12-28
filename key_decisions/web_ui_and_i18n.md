# Key Decisions: Embedded Dopamine Web UI and i18n

## Decision 1: Embedded Single-Binary Web UI via Go `embed.FS`
- **Status**: Accepted
- **Context**: DroidShadow targets zero-dependency single-binary distribution across macOS, Windows, and Linux. Users launching `droidshadow serve` should get an immediate management dashboard in their browser without running Node.js or installing external frontend files.
- **Decision Outcome**:
  - Build the React + TypeScript + Vite SPA directly into `server/internal/webui/dist/`.
  - Embed `all:dist` via Go `embed.FS` in `server/internal/webui/webui.go` and mount it at `/` alongside `/api/` inside `droidshadow serve` (with `--no-ui` to run API-only).
  - Serve hashed `/assets/*` with `Cache-Control: public, max-age=31536000, immutable`, `index.html` with `Cache-Control: no-cache`, extensionless SPA routes falling back to `index.html`, and missing asset paths returning `404`.
- **Alternatives Considered & Why Rejected**:
  - *Separate Vite/Node server in production*: Breaks single-binary deployment and introduces runtime dependencies.
  - *Server-rendered HTML templates*: Harder to deliver rich client-side file tree exploration, live ADB polling, and tactile motion transitions cleanly.
- **Consequences**: Single compiled Go binary (~zero extra runtime files) with ~258 KiB gzipped JS + ~11 KiB gzipped CSS footprint (4 workspaces, 10 palettes, 8 locales, QR/wizard/agent UI); keeping compiled assets under `server/internal/webui/dist/` enables `go build` / `go test` without requiring Node.js.

## Decision 2: "Quiet Luxury" Dopamine Aesthetics & Accessible Motion
- **Status**: Superseded in part by Decisions 6 & 7 (motion primitives and accessibility rules retained; palette tokens expanded to 10 Prism Dopamine themes)
- **Context**: Backup dashboards often feel sterile or anxiety-inducing. Adapting `SleepControl` v2.1.0's "Quiet Luxury" dopamine micro-interactions makes vault inspection and incremental syncing engaging while maintaining editorial restraint.
- **Decision Outcome**:
  - **Dual Palettes**: Warm Alabaster (`#F5F1E8` / `#1A1917` / `#E59A3C`) and Obsidian Velvet (`#111216` / `#F2EFE9` / `#F0A94E`), initialized inline in `index.html` before first paint to eliminate theme flash.
  - **Circular Iris Theme Transition**: Uses `document.startViewTransition` + `420ms` radial `clip-path` animation expanding from pointer coordinates `(clientX, clientY)` with automatic fallback on unsupported browsers or `prefers-reduced-motion: reduce`.
  - **Compositor-Safe Tactile Primitives**: `28ms`-staggered Bento reveal, restrained `±1.8°` 3D tilt + 45° specular silk sheen, squash-and-rebound emblem + halo pulse, `LiquidDot` ripple indicators, and native top-layer `<dialog>` modals with `@starting-style` / `allow-discrete` transitions. All ambient/spatial animations opt in inside `@media (prefers-reduced-motion: no-preference)`.
- **Consequences**: Tactile, responsive interface across desktop and mobile browsers without layout thrashing or ignoring reduced-motion accessibility preferences.

## Decision 3: Structured JSON i18n with English Fallback & Sandboxed Inline Preview
- **Status**: Accepted (expanded from 2 to 8 locales in Decision 7: `en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`)
- **Context**: UI copy must never be hardcoded in components, and decrypting arbitrary user-backed-up files inline in the browser requires strict content-type and origin isolation.
- **Decision Outcome**:
  - Maintain strict key parity across all 8 locales (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`) in `web/src/i18n/` with `en.json` as fallback via `I18nProvider` + `useI18n()`.
  - Serve `?inline=1` file previews from `/api/v1/snapshots/{id}/file` with extension-aware MIME types, `X-Content-Type-Options: nosniff`, and `Content-Security-Policy: default-src 'none'; sandbox`.
- **Consequences**: Clean instant runtime language switching across 8 locales and safe inline preview of photos, videos, audio, PDFs, and text/JSON snapshots.

## Decision 4: Zero-Friction Web Vault Lifecycle & macOS `.app` Launcher
- **Status**: Accepted
- **Context**: Requiring users to memorize CLI flags, pass `DROIDSHADOW_PASSWORD`, run `init` beforehand, and manually open a browser URL creates unnecessary onboarding friction.
- **Decision Outcome**:
  - Introduce `VaultManager` (`server/internal/api/vault.go`) persisting `last_repo_path` and `recent_repos` in `app.json` under `os.UserConfigDir()/DroidShadow/`, defaulting first-time users to `~/DroidShadowVault`.
  - Expose `/api/v1/vault/status`, `/inspect`, `/init`, `/unlock`, and `/lock` endpoints while returning `423 Locked` (`vault_locked`) on protected data routes and `400` (`invalid_password`) on wrong vault passphrases (keeping `401` strictly for `--token` Bearer auth).
  - Running `droidshadow` with zero arguments (or `desktop`) checks for an existing healthy instance on `127.0.0.1:8765`, binds with port fallback (`+1..+20`), and automatically launches the default OS browser.
  - Provide `scripts/build_macos_app.sh` (with `--adb <path>`) to package a double-clickable `DroidShadow.app` bundle (`LSUIElement=true`) with optional bundled `adb` in `Contents/MacOS/adb`, Homebrew/local `PATH` wiring, and executable-relative `adb` lookup (`<exeDir>/adb`, `bin/adb`, `platform-tools/adb` before `PATH`), alongside `.github/workflows/release.yml` for cross-platform release archives bundling minimal official `adb` binaries.
- **Consequences**: Users can double-click `DroidShadow.app` or run `./droidshadow` with zero arguments, set up or unlock a vault directly in the browser, switch/lock vaults dynamically, and see USB phones light up automatically via visibility-aware polling.

## Decision 5: Native macOS Menu Bar Host & Cross-Platform Graceful Shutdown
- **Status**: Accepted
- **Context**: An `LSUIElement=true` background app needs an intuitive native exit and status control without cluttering the Dock, while Windows/Linux users running zero-argument desktop mode also need a clean way to stop the server from the Web UI.
- **Decision Outcome**:
  - **Style 1 Native macOS Menu Bar Agent (`macos/DroidShadowMenuBar.swift`)**: Compiled directly via `swiftc` with zero third-party packages (`AppKit` + `Foundation`), managing `droidshadow-bin desktop --no-open` as a child process, listening for `READY_URL=` on stdout to open the exact bound URL, refreshing live vault/USB status on `menuWillOpen`, and sending `SIGTERM` (with an active-backup confirmation prompt) on Quit.
  - **Cross-Platform Graceful Shutdown (`POST /api/v1/system/shutdown`)**: Opt-in via `WithShutdownFunc` (enabled in `desktop` mode and `serve --allow-shutdown`, disabled by default on `serve`), returning `403` when disabled and `409` while an ADB backup is active. The Web UI displays a header **Quit** button + `<dialog>` confirmation modal and transitions to a serene stopped state once triggered.
  - **Bidirectional Lifecycle Sync**: When the user quits from the Web UI, `droidshadow-bin` exits `0`, causing `DroidShadowMenuBar` to exit cleanly too; conversely, quitting from the macOS menu bar sends `SIGTERM` to shut down the Go server and close the repository safely.
- **Consequences**: Familiar macOS menu bar ergonomics (matching Ollama / Tailscale / Syncthing-macOS) with zero browser-engine bloat, plus safe cross-platform shutdown from the Web UI.

## Decision 6: Prism Dopamine Palette Harmonization & Native `AppIcon.icns` (Option A1)
- **Status**: Accepted (Supersedes warm alabaster/obsidian muted tones in Decision 2)
- **Context**: User feedback requested a brighter, higher-fashion dopamine palette where the foreground phone stands out cleanly against a prism-lit backdrop, unifying the macOS `.app` icon and the Web UI under one cohesive visual identity.
- **Decision Outcome**:
  - **Option A1 `AppIcon.iconset` (`macos/AppIcon.iconset/`)**: Rendered a 10-size transparent RGBA macOS iconset featuring a frosted pearl-white crystal smartphone over a luminous tangerine-gold shield and electric cobalt-to-violet-to-coral prism gradient, clipped to a continuous superellipse squircle with soft drop shadow and compiled via `iconutil -c icns` inside `scripts/build_macos_app.sh`.
  - **Prism Pearl & Prism Twilight Web Themes (`web/src/styles/editorial.css`, `web/index.html`)**: Preserved `alabaster`/`obsidian` storage keys for zero breakage while updating tokens to Prism Pearl (`#f6f4fb` + frosted glass cards) and Prism Twilight (`#0f1124` + twilight glass), paired with a diagonal Cobalt -> Orchid Violet -> Coral-Amber ambient aurora canvas, prism-gradient primary CTAs and victory stats, and a matching inline SVG favicon.
- **Consequences**: Strong visual continuity across Finder (`AppIcon.icns`), browser tab favicon, and the interactive dashboard while preserving `prefers-reduced-motion` accessibility and contrast legibility.

## Decision 7: Focused Workspace/Settings Separation, Guided Connect Wizard & 10 Artistic Color Systems
- **Status**: Accepted
- **Context**: As DroidShadow accumulated capabilities (USB ADB, Wi-Fi ADB, All-Wireless mTLS QR pairing, Glob Excludes, Homescreen Capture, Vault GC, Vault Verify, and ADB Diagnostics), placing all controls inside a single flat `VaultStage` card and bottom workspace tabs overwhelmed non-technical users. Additionally, users requested quick, memorable placement for the Homescreen Capture switch, persistent top-right language/theme switching, tighter grid/card alignment, and at least 5 light + 5 dark contemporary artistic color systems.
- **Decision Outcome**:
  - **Left Navigation Rail + 4 Workspaces (`App.tsx`)**: Split the unlocked dashboard into **Overview** (backup stage + equal-height deduplication ring + subgrid-aligned recent 3 snapshots + subgrid-aligned 3-step onboarding strip for empty vaults), **Time Machine** (snapshot timeline + Files/Personal/Apps/Device tabs), **Devices** (symmetric 2-column USB/Wi-Fi ADB, Companion APK install, and paired mTLS devices), and **Settings** (Backup Preferences, Appearance & Language, Vault Maintenance with flat non-nested subcards, and collapsed-by-default Advanced Diagnostics).
  - **Intentional High-Frequency Control Duplication**: Keep **Capture homescreen layout** (`DopamineSwitch`) visible directly beside the primary Backup button on Overview AND inside Settings; keep the **8-locale Language selector** and **10-palette ThemePicker** (2-column Light/Dark header popover + 5-column Settings gallery) accessible in both the top-right header and Settings.
  - **3-Stage Guided Connect Wizard (`SetupGuideModal.tsx`)**: Replaced flat parallel connection tabs with a `Choose Mode -> Connect & Pair -> Ready` stepper with subgrid-aligned 3-column scenario cards, single-step focus, and live SSE/polling auto-advancement to a celebration screen.
  - **10 Artistic Palettes & Modern CSS Alignment (`theme.ts`, `editorial.css`, `index.html`)**: Expanded `Theme` to 5 Light (`alabaster`, `bauhaus`, `monet`, `mint`, `peach`) and 5 Dark (`obsidian`, `nordic`, `aurora`, `sakura`, `mocha`) palettes using progressive `in oklab` gradient interpolation, Circular Iris transitions, unified `34px` header control height (`--ctrl-h`), CSS `subgrid` alignment across multi-card rows, `scrollbar-gutter: stable`, `overflow: clip`, and `forced-color-adjust: none` scoped strictly to color swatches.
- **Consequences**: Cleaner first-impression hierarchy and magazine-grade alignment across all cards and controls while keeping power-user diagnostics one click away; centralized `useDeviceSyncState` prevents drift across duplicated Overview and Settings controls.

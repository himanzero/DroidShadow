# Dev Log: PC Web UI Redesign (Workspaces, Guided Wizard, 10 Artistic Themes) & App Icon Fix

- **Timestamp**: 2026-12-06T22:47:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
1. **Fix Wrong Icon Asset (`docs/assets/app_icon.png`)**: `docs/assets/app_icon.png` previously contained an early prototype cat image instead of the canonical Prism Dopamine app icon used by macOS (`macos/AppIcon.iconset/icon_512x512.png`) and Android. Also remove the unreferenced legacy `macos/Resources/couture_cat.png`.
2. **Declutter the PC Web UI for Everyday Users**: The previous dashboard placed backup controls, exclude rules, Companion APK installation, Wi-Fi ADB, mTLS QR pairing, and low-level diagnostics on a single flat board. Users requested clearer separation between daily functional workspaces and settings/maintenance, step-by-step guided connection/pairing, richer Dopamine micro-interactions, and multiple color palettes—while intentionally keeping the **Capture homescreen layout** toggle near the Backup button and keeping **Language** & **Color Palette** selectors immediately accessible in the top-right header as well as in Settings.

## Technical Decisions Made
- **Workspace & Settings Architecture (`web/src/App.tsx`, `web/src/lib/useDeviceSyncState.ts`)**:
  - Replaced the flat single-page layout with a responsive left navigation rail + 4 focused workspaces: **Overview**, **Time Machine**, **Devices**, and **Settings** (with `DiagnosticsPanel` split into `maintenance` and collapsible `advanced` sections).
  - Extracted shared excludes, homescreen preference, paired mTLS device info, Companion APK installation, and screen-lock precheck state into `useDeviceSyncState` so duplicated controls stay synchronized across Overview, Devices, Settings, and the Connect Wizard.
  - Added `OnboardingGuide.tsx` (3-step checklist on Overview when `snapshots.length === 0`) and a 3-card Recent Snapshots strip on Overview.
- **High-Frequency Control Placement**:
  - Kept the **Capture homescreen layout** `DopamineSwitch` directly beneath the Backup CTA in `VaultStage.tsx` AND in `SettingsPanel.tsx`.
  - Kept the **8-locale Language `<select>`** and **10-palette `ThemePicker`** both in the top-right header and inside `SettingsPanel.tsx`.
- **Step-by-Step Guided Connect Wizard (`web/src/components/SetupGuideModal.tsx`)**:
  - Rebuilt into a 3-stage wizard (`Choose Mode` → `Connect & Pair` → `Ready`) with 3 scenario cards (**All-Wireless Daily Sync**, **USB Cable Direct**, **Wi-Fi ADB**), single-step focus cards, live SSE/polling auto-advance when an ADB device authorizes or a new mTLS device pairs, and a celebration completion state with one-click **Start Backup Now**.
  - **Wi-Fi ADB mDNS Chip Flow**: Clicking a discovered `Connect` mDNS chip while on Step 1 (Pair Device) keeps the user on Step 1, pre-fills the phone IP prefix into `Pairing IP : Port`, saves the full `IP:connectPort` for Step 2, and displays an inline hint directing the user to open *"Pair device with pairing code"* on the phone for the pairing port and 6-digit code.
  - Replaced raw ADB state strings (`device`, `unauthorized`, `offline`) and unlabelled duplicate rows in `DevicesPanel.tsx` with localized status badges and transport labels (`USB Cable`, `Wi-Fi IP`, `Wi-Fi Auto (mDNS)`), and clarified the exact Android Companion navigation path (`Settings → 03 Wireless Pairing (mTLS) → Scan QR Code`) in `guide.mtls.desc` and `wizard.mtlsWaitingScan`.
- **10 Artistic Palettes & Modern CSS Precision Polish (`theme.ts`, `index.html`, `editorial.css`, `DopamineSwitch.tsx`, `ThemePicker.tsx`, `DedupVictoryCard.tsx`, `OnboardingGuide.tsx`, `DevicesPanel.tsx`, `SettingsPanel.tsx`, `DiagnosticsPanel.tsx`)**:
  - Expanded `Theme` to **10 artistic palettes** — 5 Light (`alabaster` Prism Pearl, `bauhaus` Bauhaus Gallery, `monet` Monet Waterlily, `mint` Kyoto Matcha, `peach` Terracotta Sun) and 5 Dark (`obsidian` Prism Twilight, `nordic` Nordic Fjord, `aurora` Tokyo Cyber, `sakura` Velvet Rose, `mocha` Espresso Gold) — with progressive `in oklab` gradient interpolation, pre-paint validation in `index.html`, `color-scheme` declarations, `forced-color-adjust: none` scoped strictly to color swatches, a symmetric 2-column header popover (Light | Dark) using accessible button-group semantics, a 5-column subgrid Settings gallery, and Circular Iris transitions.
  - Eliminated ragged edges and layout jitter following `modern-web-guidance` (`css-layout`, `card`, `color`, `viewport-aware-dropdowns`, `visual-effects`): unified `--ctrl-h: 34px` header control height & centered brand mark alignment, `scrollbar-gutter: stable`, `overflow: clip` on cards, CSS Grid `subgrid` alignment on Onboarding 3-step cards, Recent Snapshots 3-column strip, Connect Wizard 3-column choice cards, and 5-column Theme Gallery cards; equal-height flex columns for `DedupVictoryCard` and `DevicesPanel`; horizontal `flex-shrink: 0; white-space: nowrap` status pills/buttons in `.kv-row` & `.device-row-main` so long mDNS serials ellipsis-truncate instead of crushing status badges vertically; and flat non-nested `.settings-subcard` styling for embedded `DiagnosticsPanel` maintenance/advanced cards with bottom-aligned action rows.
  - Added `ShieldOrbitEmblem`, `DopamineSwitch`, progress shimmer sweep, radial SVG deduplication efficiency ring with collapsible technical details, and `prefers-reduced-motion` safeguards.
- **Icon Cleanup & Version Bump (`0.2.0 (001)`)**:
  - Replaced `docs/assets/app_icon.png` with `macos/AppIcon.iconset/icon_512x512.png` (512×512 RGBA PNG).
  - Deleted `macos/Resources/couture_cat.png` and removed the empty `macos/Resources/` directory.
  - Bumped release version across server, Web UI, Android (`versionCode = 8`, `versionName = "0.2.0 (001)"`), and macOS bundle (`CFBundleShortVersionString = 0.2.0`, `CFBundleVersion = 001`).

## Files Created, Modified, or Deleted
- `docs/assets/app_icon.png` (Replaced with canonical 512×512 Prism Dopamine PNG)
- `docs/assets/webui-pearl.png`, `docs/assets/webui-twilight.png` (Regenerated `1280×800` screenshots against the redesigned `v0.2.0 (001)` Web UI)
- `macos/Resources/couture_cat.png` (Deleted, along with empty `macos/Resources/`)
- `web/index.html` (Updated inline pre-paint theme guard for 10 themes)
- `web/src/lib/theme.ts` (Added `THEME_OPTIONS`, `isValidTheme`, `getThemeOption`, 10-theme union)
- `web/src/lib/useDeviceSyncState.ts` (Created shared device/prefs/excludes/APK/backup-precheck hook)
- `web/src/components/Icons.tsx` (Added navigation, palette, wizard, switch, and `ShieldOrbitEmblem` icons)
- `web/src/components/DopamineSwitch.tsx` (Created tactile spring toggle switch)
- `web/src/components/ThemePicker.tsx` (Created header popover and Settings gallery theme picker)
- `web/src/components/OnboardingGuide.tsx` (Created 3-step empty-vault onboarding strip)
- `web/src/components/DevicesPanel.tsx` (Created dedicated Devices & Companion hub)
- `web/src/components/SettingsPanel.tsx` (Created dedicated Settings & Maintenance workspace)
- `web/src/components/SetupGuideModal.tsx` (Upgraded to 3-stage guided Connect Wizard)
- `web/src/components/VaultStage.tsx` (Decluttered hero card with living emblem and adjacent homescreen toggle)
- `web/src/components/DedupVictoryCard.tsx` (Added radial SVG efficiency ring and collapsible technical details)
- `web/src/components/DiagnosticsPanel.tsx` (Added `section` prop for `maintenance` vs `advanced` placement)
- `web/src/App.tsx` (Refactored into 4-workspace shell with minimal header and left navigation rail)
- `web/src/styles/editorial.css` (Added 8 new artistic palette definitions, workspace layout, subgrid alignment, wizard, switch, device-row, and gallery styles)
- `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json` (Added and verified 674 keys with 100% parity across all 8 locales)
- `server/internal/webui/dist/` (Rebuilt production Vite bundle embedded via `go:embed`)
- `server/internal/api/server.go`, `web/package.json`, `android/app/build.gradle.kts`, `android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt`, `scripts/build_macos_app.sh` (Updated version to `0.2.0 (001)` / `versionCode = 8`)
- `docs/ARCHITECTURE.md`, `key_decisions/web_ui_and_i18n.md`, `README.md` (Synced specifications in English)
- `dev_logs/2026-12-06_pc_ui_redesign_wizard_themes_and_icon_fix.md` (Created)

## Verification & Testing Results
- **i18n Parity Check**: Verified `674` keys with 100% parity across all 8 locale JSON files (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`).
- **TypeScript & Vite Production Build** (`cd web && npm run typecheck && npm run build`): Exited `0`; built 115 modules into `server/internal/webui/dist/`.
- **Go Tests** (`cd server && go test ./internal/webui/... ./internal/api/...`): Passed (`webui` & `api`).

# Dev Log: Web UI & Android Companion Typography, Spacing, and Anti-Wrap Polish

- **Timestamp**: 2026-11-21T22:12:00+08:00
- **Author / Agent**: Antigravity

## 1. Context & Objective
Across narrower desktop viewports and 360dp-class Android phone screens, several buttons, table cells, header pills, and card headers could wrap mid-label or sit slightly flush against container edges. This polish pass refines typography scales, padding rhythm, and flex/flow wrapping rules across both the Embedded Web UI and Android Companion App.

## 2. Key Technical Decisions & Changes
- **Embedded Web UI (`web/src/styles/editorial.css`)**:
  - Set explicit base typography (`font-size: 14px; line-height: 1.58`) on `html, body` and widened `.ds-shell` to `max-width: 1280px` with `padding: 28px 32px 56px` on desktop and `padding: 16px 14px 40px` below `680px`.
  - Added `white-space: nowrap; flex-shrink: 0` across `.editorial-btn`, `.pill-badge`, `.tab-btn`, `.file-action-btn`, and `.tag-chip` so button and badge labels never wrap vertically into two lines.
  - Tuned `.ds-header` (`flex-wrap: wrap`, `min-width: 0` on `.ds-brand`, right-aligned `.ds-header-actions`) and `.toolbar` / `.search-box` (`flex: 1 1 200px; max-width: 320px`) so filter/restore controls stay single-line alongside the search input across wider viewport ranges.
  - Enforced `white-space: nowrap` on `.file-table th, td` (keeping `.file-name-cell` wrap-friendly at `min-width: 200px; max-width: 460px`), centered the selection checkbox column, and increased `.editorial-card` (`22px 24px`) and `.dialog-head` / `.dialog-body` (`16px 22px` / `20px 22px`) padding.
- **Android Companion App (`android/` & `server/internal/adb/client.go`)**:
  - Added a dedicated `DriodShadowTypography` scale in `ui/theme/Theme.kt` with balanced `sp` sizes and `lineHeight` ratios for CJK + Latin mixed text.
  - Increased outer screen padding (`horizontal = 20.dp, vertical = 18.dp`), card corner radius (`20.dp`), card padding (`18.dp`), `HeroCard` padding (`22.dp`), and `StatusBox` padding (`horizontal = 14.dp, vertical = 11.dp`).
  - Replaced rigid `Row` action groups with `FlowRow` in `MtlsPairingCard`, `BackgroundSyncCard` (interval chips), and `RestorePersonalCard`, and applied `maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis` with balanced `PaddingValues` on action buttons so buttons wrap as whole controls rather than breaking label text across lines.
  - Updated `adb.Client.InstallAPK` (`server/internal/adb/client.go`) to pass `--user 0` during `adb install -r` (with fallback if `--user` is unrecognized), preventing multi-user / ColorOS sub-profile devices (e.g., `User 10`) from updating only the secondary user and leaving the main launcher (`User 0`) without an app icon.

## 3. Files Modified / Created
- `web/src/styles/editorial.css` (Modified)
- `server/internal/webui/dist/*` (Rebuilt embedded Web UI bundle)
- `server/internal/adb/client.go` (Modified)
- `android/app/src/main/kotlin/com/driodshadow/companion/ui/theme/Theme.kt` (Modified)
- `android/app/src/main/kotlin/com/driodshadow/companion/MainActivity.kt` (Modified)
- `dev_logs/2026-11-21_ui_typography_and_layout_polish.md` (Created)

## 4. Verification & Test Results
- **Embedded Web UI Build**: `cd web && npm run build` (`tsc --noEmit && vite build`) exited `0` (`443ms`).
- **Android Unit Tests & Debug APK**: `./gradlew testDebugUnitTest assembleDebug` -> `BUILD SUCCESSFUL in 9s`.
- **Go Full Test Suite**: `cd server && go test -count=1 ./...` passed across all 8 testable packages (`adb` `1.034s`, `api` `2.524s`, `chunker` `1.493s`, `crypto` `2.616s`, `launcher` `3.730s`, `repo` `3.265s`, `tlsauth` `4.322s`, `webui` `4.870s`).

## 5. Follow-up / Known Limitations
- Layout spacing was verified through CSS/Compose inspection and full compilation/test suites; visual verification on specific ultra-narrow (<340dp) devices can be refined further if needed.

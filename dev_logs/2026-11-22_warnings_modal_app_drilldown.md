# Two-Level App-Grouped Drill-Down for Backup Warnings Modal

- **Timestamp**: 2026-11-22T20:44:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

When an ADB backup completes with warnings (primarily Android 11+ scoped storage `Permission denied` errors under `/sdcard/Android/data|obb|media/<package>`), `WarningsModal` previously rendered all raw `stderr` lines in a flat list. Users had to scan dozens or hundreds of raw paths just to understand which apps were inaccessible.

## Technical Decisions Made

- **Frontend Warning Parsing & Grouping (`web/src/components/WarningsModal.tsx`)**:
  - Added `parseWarningsSummary` to extract `Android/(data|obb|media)/<packageName>` segments and group warnings by package name, tracking affected scopes (`data`, `obb`, `media`) and warning counts, while isolating non-app warnings into an `Other Path Warnings` group.
  - Added optional `snapshotId` prop (passed from `VaultStage.tsx`) to fetch `installed_apps` structured metadata when available and map package names to human-readable app labels, falling back silently to package names if unavailable.
- **Two-Level Progressive Drill-Down UI**:
  - **Level 1 (Restricted Apps Summary)**: Default view whenever app-scoped warnings are detected, showing app cards (app label/package, restricted scope chips, warning count) and a searchable filter.
  - **Level 2 (Raw Warnings Detail)**: Clicking any app card or the "Other Path Warnings" card drills down to the filtered raw lines with a `← Back to Apps` breadcrumb, search box, and `Copy All` action. A segmented tab (`Restricted Apps` / `All Raw`) allows switching directly between summary and full raw logs.
- **Styling & i18n**:
  - Added `.warnings-tabs`, `.warnings-tab`, `.warnings-breadcrumb`, and `.warning-app-card` styles in `web/src/styles/editorial.css`.
  - Added localized strings across all 8 `web/src/i18n/*.json` files and rebuilt `server/internal/webui/dist/`.

## Files Created or Modified

- `web/src/components/WarningsModal.tsx`
- `web/src/components/VaultStage.tsx`
- `web/src/styles/editorial.css`
- `web/src/i18n/*.json` (8 locales)
- `server/internal/webui/dist/`
- `dev_logs/2026-11-22_warnings_modal_app_drilldown.md`

## Verification & Testing Results

- `cd web && npm run build`: `tsc --noEmit` and `vite build` succeeded cleanly.
- `cd server && go test ./...`: all Go packages passed (including `internal/webui`).

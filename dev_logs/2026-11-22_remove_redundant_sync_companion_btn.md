# Remove Redundant Companion Sync Button from VaultStage Toolbar

- **Timestamp**: 2026-11-22T20:50:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

In `VaultStage.tsx`, the ADB action toolbar displayed both a secondary `Sync Personal Data` button (`handleSyncCompanion`) and the primary `Backup Now` button (`onStartBackup`). Because `POST /api/v1/adb/backup` already triggers `TriggerCompanionSync` automatically upon completion (`includeCompanion = true`), and the Companion app can also sync files when enabled, having two differently styled buttons with overlapping behavior created UX confusion.

## Technical Decisions Made

- **Option A — Remove Redundant Button (`web/src/components/VaultStage.tsx`)**:
  - Removed the secondary `Sync Personal Data` button, `syncingCompanion` state, `handleSyncCompanion` callback, and unused `syncCompanion` / `RefreshIcon` imports from `VaultStage.tsx`.
  - Kept `Install Companion App` (secondary) and `Backup Now` / `Wi-Fi Backup Now` (primary) as the clean two-button ADB toolbar, while preserving `POST /api/v1/adb/sync-companion` and wireless Companion controls for independent mobile/wireless triggers.
  - Rebuilt `server/internal/webui/dist/`.

## Files Created or Modified

- `web/src/components/VaultStage.tsx`
- `server/internal/webui/dist/`
- `dev_logs/2026-11-22_remove_redundant_sync_companion_btn.md`

## Verification & Testing Results

- `cd web && npm run build`: `tsc --noEmit` and `vite build` succeeded with 0 errors.
- `cd server && go test ./internal/webui/...`: passed.

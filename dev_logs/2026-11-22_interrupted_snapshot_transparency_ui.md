# Interrupted Backup Snapshot Transparency & Color Coding

- **Timestamp**: 2026-11-22T20:27:30+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

To ensure complete transparency when a backup is interrupted mid-transfer (via ADB disconnect, skipped files, or wireless network drop), partial/interrupted backup records should be visibly recorded, labeled as "Backup Interrupted", and visually distinguished with dedicated warning colors without polluting incremental baselines (`latest`).

## Technical Decisions Made

- **Snapshot Metadata (`server/internal/repo/types.go`, `repo.go`)**:
  - Added `Incomplete`, `SkippedFiles`, and `InterruptReason` fields to `repo.Snapshot`.
  - Updated `Repo.GetSnapshot("latest")` to skip `Incomplete` snapshots so incremental backups and default restores always use the latest complete snapshot as baseline.
- **Partial Snapshot Recording on Interrupt (`server/internal/adb/backup.go`, `adb_handlers.go`, `session.go`, `sse.go`)**:
  - Updated `adb.BackupDevice` (and `resolveBaseline`) to skip `Incomplete` baselines, mark snapshots with `SkippedFiles > 0` as `Incomplete`, and write a partial `Incomplete: true` snapshot with `InterruptReason` when a fatal disconnect occurs after partial progress (still returning the fatal error so the job state is `failed` while emitting `snapshot_committed` to refresh the UI).
  - Added `Session.CommitIncomplete` in `session.go` and updated `expireStaleSyncAndSessions` in `sse.go` to persist an `Incomplete` snapshot if partial data was recorded and transition `wirelessState` to `"interrupted"` instead of silently resetting to `"idle"`.
- **Web UI & i18n (`web/src/components/SnapshotTimeline.tsx`, `VaultStage.tsx`, `editorial.css`, `api.ts`, `i18n/*.json`)**:
  - Added amber warning styling (`.timeline-card-incomplete`, `.tag-chip-warn`, `.vault-wireless-interrupted`) across light and dark themes.
  - Updated `SnapshotTimeline` to render the `Backup Interrupted` badge on incomplete snapshots and attach the `Latest` badge only to the newest complete snapshot.
  - Updated `VaultStage` to render a dedicated interrupted banner when `wirelessSync.state === 'interrupted'`.
  - Added translations across all 8 locale files and rebuilt `server/internal/webui/dist/`.

## Files Created or Modified

- `server/internal/repo/types.go`
- `server/internal/repo/repo.go`
- `server/internal/adb/backup.go`
- `server/internal/adb/adb_test.go`
- `server/internal/api/adb_handlers.go`
- `server/internal/api/session.go`
- `server/internal/api/sse.go`
- `server/internal/api/sse_test.go`
- `web/src/lib/api.ts`
- `web/src/styles/editorial.css`
- `web/src/components/SnapshotTimeline.tsx`
- `web/src/components/VaultStage.tsx`
- `web/src/i18n/*.json` (8 locales)
- `server/internal/webui/dist/`
- `dev_logs/2026-11-22_interrupted_snapshot_transparency_ui.md`

## Verification & Testing Results

- `cd web && npm run build`: `tsc --noEmit` and `vite build` succeeded cleanly.
- `cd server && go test ./...`: all packages passed.

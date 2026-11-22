# Fix Incremental Baseline Skipping & Repeated File Pulls

- **Timestamp**: 2026-11-22T21:18:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

After marking snapshots with `skippedFiles > 0` as `Incomplete: true` and skipping all `Incomplete` snapshots in `resolveBaseline`, any normal Android ADB backup that encountered even a single scoped-storage `Permission denied` file was treated as `Incomplete`. Subsequent incremental backups ignored that snapshot as a baseline and repeatedly re-pulled all unchanged files.

## Technical Decisions Made

- **Reserve `Incomplete` for True Interruptions (`server/internal/adb/backup.go`, `web/src/components/SnapshotTimeline.tsx`)**:
  - Completed ADB backups with `skippedFiles > 0` (where `firstErr == nil`) now keep `Incomplete: false` (still recording `SkippedFiles` and warnings).
  - Updated `SnapshotTimeline.tsx` to check `Boolean(snap.incomplete)` rather than `skipped_files > 0` for the "Backup Interrupted" badge.
- **Merge Newer Incomplete Snapshots into Incremental Baseline (`server/internal/adb/backup.go`)**:
  - Updated `resolveBaseline` to merge files from the newest complete ADB snapshot together with any newer `Incomplete` snapshots (newest entry wins per path), ensuring files already transferred before an interruption are never re-pulled on the next backup.

## Files Created or Modified

- `server/internal/adb/backup.go`
- `server/internal/adb/adb_test.go`
- `web/src/components/SnapshotTimeline.tsx`
- `server/internal/webui/dist/`
- `dev_logs/2026-11-22_fix_incremental_baseline_skip_bug.md`

## Verification & Testing Results

- Updated `TestBackupDeviceAbortsOnDisconnectAndRejectsTruncatedStream` in `server/internal/adb/adb_test.go` to assert `0` re-pulled files on incremental backup immediately following a backup with skipped files.
- `cd web && npm run build`: succeeded cleanly.
- `cd server && go test ./...`: all Go packages passed.

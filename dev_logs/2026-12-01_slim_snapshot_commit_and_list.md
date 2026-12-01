# Slim Snapshot Summaries on Commit, List & SSE + Lazy File Loading

- **Timestamp**: 2026-12-01 08:36 +08:00
- **Author / Agent**: Antigravity

## Context & Motivation
During Android Companion personal-dataset archiving (`Archiving personal datasets…`) right after a PC wireless ADB backup, all 4 datasets (`contacts`, `sms`, `call_logs`, `calendar`) uploaded and merged cleanly into the 23.87 MB snapshot on disk, yet the final `POST /api/v1/sessions/{id}/commit` timed out on the phone after 60s.

Root cause investigation showed:
1. `handleSessionCommit` returned the full `*repo.Snapshot` (~23.9 MB including all `/sdcard` `Files` entries) over `adb reverse` back to the Companion App, which only reads `{"id": "..."}` and has a 60s `readTimeout`.
2. `publishEvent("snapshot_committed", snap)`, `ADBBackupState.Snapshot`, and `GET /api/v1/snapshots` also serialized the full `Files` slices (up to ~120 MB across 5 snapshots), choking SSE connections and the Android Restore tab.
3. `Session.Commit` for structured-only companion updates called `r.ListSnapshots()`, decrypting and parsing all historical `.snap` files instead of stopping at the newest ADB snapshot.

## Technical Decisions Made
- Added `Repo.ListSnapshotIDs()` in `server/internal/repo/repo.go` returning snapshot IDs sorted newest-first without decrypting snapshot payloads, and updated `Session.Commit` in `server/internal/api/session.go` to load only the latest matching ADB (or newest) snapshot.
- Added `snapshotSummary(snap)` in `server/internal/api/server.go` (shallow copy with `Files = nil`) and used it in `handleSessionCommit`, `handleSnapshotsList` (defaulting to summaries unless `?include_files=1`), `ADBBackupState.Snapshot`, and `snapshot_committed` SSE events.
- Updated `web/src/App.tsx` to lazily load full file manifests via `fetchSnapshot(id)` (`GET /api/v1/snapshots/{id}`) only when the `Files` tab is active, keeping timeline, stage, structured tabs, and SSE instant.

## Files Created or Modified
- `server/internal/repo/repo.go`: Added `ListSnapshotIDs()`.
- `server/internal/api/session.go`: Optimized structured-only `Commit` to scan `ListSnapshotIDs()` newest-first.
- `server/internal/api/server.go`, `adb_handlers.go`, `sse.go`: Added `snapshotSummary` and used it for `/commit`, `GET /api/v1/snapshots`, `ADBBackupState.Snapshot`, and `snapshot_committed` SSE events.
- `server/internal/api/server_test.go`, `sse_test.go`: Added assertions verifying summary responses omit `Files` while `GET /api/v1/snapshots/{id}` and persisted repo snapshots retain full `Files`.
- `web/src/App.tsx`, `server/internal/webui/dist/`: Lazy-loaded full snapshot detail for `FileExplorer` and rebuilt embedded Web UI assets.
- `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`: Synced snapshot summary and lazy-loading specifications.
- `dev_logs/2026-12-01_slim_snapshot_commit_and_list.md`: Added this engineering log.

## Verification & Testing Results
- `cd server && go test ./...`: All packages passed.
- `cd web && npm run build`: Passed (`tsc --noEmit && vite build`).

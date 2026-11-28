# Dev Log: mTLS Wireless Backup Inheritance for App Inventory and Homescreen Screenshots

- **Timestamp**: 2026-11-28T23:14:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Wireless (`protocol-v1` / mTLS) companion backups cannot directly export `installed_apps` or capture launcher `homescreen_pages` due to Android sandbox restrictions. Previously, `Session.buildAndWriteSnapshotLocked` explicitly skipped `installed_apps` when copying `BaselineStructured`, and `Session` did not track or inherit `HomescreenPages` from the baseline snapshot. As a result, wireless backups lost both the App Inventory (`installed_apps`) and homescreen layout screenshots (`homescreen_pages`).

## Technical Decisions Made
1. **Inherit `installed_apps` in `Session.buildAndWriteSnapshotLocked`**:
   - Removed the `k == "installed_apps"` exclusion when copying `BaselineStructured` into non-incomplete `protocol-v1` snapshots (while still excluding `device_info`, which is per-session). Any `installed_apps` explicitly uploaded during the session still overrides the inherited entry.
2. **Inherit `HomescreenPages` in `Session`**:
   - Added `BaselineHomescreenPages []repo.HomescreenPage` to `Session` and deep-copied it into `Snapshot.HomescreenPages` on non-incomplete commits, accounting for page byte sizes and reused chunks in `Snapshot.Stats`.
3. **Same-Device History Fallback in `handleSessionStart`**:
   - Extracted `HomescreenPages` from the direct baseline snapshot in `handleSessionStart`.
   - Added `inheritMissingSessionAssets` to fall back to the most recent complete snapshot matching the same `DeviceID` (never matching by `DeviceModel` to avoid cross-device contamination) when `installed_apps` or `HomescreenPages` are missing from the direct baseline (e.g., when upgrading from a prior wireless snapshot created before this fix).

## Files Created or Modified
- `server/internal/api/session.go`: Added `BaselineHomescreenPages`, retained `installed_apps` during baseline structured inheritance, and copied `BaselineHomescreenPages` into committed non-incomplete snapshots with stats accounting.
- `server/internal/api/server.go`: Populated `sess.BaselineHomescreenPages` in `handleSessionStart` and added `cloneHomescreenPages` + `inheritMissingSessionAssets`.
- `server/internal/api/server_test.go`: Added `TestSessionInheritsInstalledAppsAndHomescreenPages` covering direct/fallback inheritance, cross-device isolation, and `CommitIncomplete` exclusion.
- `docs/PROTOCOL.md`: Updated Phase 5 inheritance & safety notes to document `installed_apps` and `homescreen_pages` preservation.
- `dev_logs/2026-11-28_mtls_inherit_apps_homescreen.md`: Added this dev log.

## Verification & Testing Results
- Ran `cd server && go test ./...` — all packages passed.

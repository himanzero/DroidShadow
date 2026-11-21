# Dev Log: Web UI Batch Restore, Streaming ZIP Export & ADB Push Recovery

- **Timestamp**: 2026-11-21T17:24:00+08:00
- **Author / Agent**: Antigravity

## 1. Context & Objective
Although DriodShadow already supported CLI full-snapshot restoration (`driodshadow restore`) and single-file inline preview/download in the embedded Web UI, users could not selectively batch-restore folders/files, stream multi-item `.zip` downloads, or push backed-up data back onto a connected Android phone over ADB from the browser.

This milestone delivers end-to-end **Web UI Batch & Full-Snapshot Restore + ADB Push Recovery** across the repository engine, ADB transport, HTTP/SSE server, and 8-locale Web UI.

## 2. Key Technical Decisions & Changes
- **Selective, Cancellable Repository Extraction & Streaming ZIP (`server/internal/repo/restore.go`, `backup.go`)**:
  - Added `SelectSnapshotEntries(snap, paths)` to resolve exact file paths and recursive directory prefixes (deduplicated in manifest order with traversal validation via `ValidateRelPath`).
  - Added `RestoreWithOptions(ctx, snap, destDir, opts)` with atomic temp-file writes + rename, `"skip"` (default) and `"overwrite"` conflict policies, mtime/mode preservation, `ctx.Err()` cancellation, and per-file `RestoreProgress` callbacks. Refactored `RestoreSnapshot` to delegate cleanly to `RestoreWithOptions(..., Conflict: "overwrite")`.
  - Added `WriteZipArchive(ctx, snap, paths, w)` using Go `archive/zip` to decrypt and stream selected files/folders on the fly without staging an intermediate archive on disk.
- **Safety-Confined ADB Push Restoration (`server/internal/adb/client.go`, `restore.go`)**:
  - Added `validateRemoteAbsPath`, `EnsureRemoteDir` (`adb shell mkdir -p <quoted>`), `PushFile` (`adb -s <serial> push <local> <remote>`), and `SetRemoteMtime` (`TZ=UTC0 touch -m -t YYYYMMDDhhmm.ss <quoted>`).
  - Implemented `RestoreToDevice(ctx, repo, snap, destRoot, opts)` confined strictly to `/sdcard` or `/storage/emulated/0` (or subdirectories thereof) via `validateRestoreRemoteRoot`.
  - Pre-scans target paths with `ScanRemoteFiles` when `conflict == "skip"`, caches created remote parent directories per job, decrypts each chunk stream to a short-lived temp file, preserves `mtime` via `os.Chtimes` before push and best-effort `SetRemoteMtime` after push, and immediately removes the temp file (`defer os.Remove`).
- **Async Restore API, SSE Progress & Concurrency Guards (`server/internal/api/restore_handlers.go`, `server.go`, `sse.go`, `adb_handlers.go`)**:
  - Added `POST /api/v1/snapshots/{id}/restore` (`202 Accepted` async job), `GET /api/v1/restore/status`, `POST /api/v1/restore/cancel`, and `POST /api/v1/snapshots/{id}/zip`.
  - Restricted `target: "local"` restores to loopback clients (`isLoopbackRemote`) returning `403 Forbidden` otherwise.
  - Emits live `restore_state` frames on `GET /api/v1/events` (including initial state on connect).
  - Guarded vault mutations (`init`, `unlock`, `lock`, `gc`), snapshot deletion, server shutdown (`restore_running`), and `adb/backup` with `409 Conflict` when a restore job is running, and blocked `adb` restores when an ADB backup is active (`backup_running`). Tracked active restore goroutines via `restoreWG` in `Server.Close()`.
- **Embedded Web UI Multi-Select Explorer & Restore Modal (`web/src/lib/api.ts`, `FileExplorer.tsx`, `RestoreModal.tsx`, `App.tsx`, `web/src/i18n/*.json`)**:
  - Extended `api.ts` with `RestoreJobState`, `StartRestoreReq`, `startSnapshotRestore`, `fetchRestoreStatus`, `cancelRestore`, `downloadSnapshotZip`, and `restore_state` SSE dispatch.
  - Added folder/file multi-select checkboxes, tri-state select-all header checkbox, batch action bar (`Download .zip`, `Restore Selected`, `Clear`), toolbar `Restore Snapshot` button, and per-row `ZIP` / `Restore` actions in `FileExplorer.tsx`.
  - Created `RestoreModal.tsx` with a native top-layer `<dialog>` supporting Local PC Folder vs. Push to Phone (ADB) tabs, connected device picker, `/sdcard` vs. `/sdcard/DriodShadowRestored` quick preset chips, `skip` / `overwrite` policy toggle, live SSE progress bar, warnings viewer, and cancellation.
  - Added 38 new flat i18n keys (`files.*`, `quit.errRestoreRunning`, `restore.*`) across all 8 locale files (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`), bringing each catalog to 330 keys.
- **Spec Docs Synchronized**:
  - Updated `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, and `README.md` (English only).

## 3. Files Modified / Created
- `server/internal/repo/restore.go` (Created)
- `server/internal/repo/restore_test.go` (Created)
- `server/internal/repo/backup.go` (Modified)
- `server/internal/adb/restore.go` (Created)
- `server/internal/adb/client.go` (Modified)
- `server/internal/adb/adb_test.go` (Modified)
- `server/internal/api/restore_handlers.go` (Created)
- `server/internal/api/restore_test.go` (Created)
- `server/internal/api/server.go` (Modified)
- `server/internal/api/sse.go` (Modified)
- `server/internal/api/adb_handlers.go` (Modified)
- `web/src/lib/api.ts` (Modified)
- `web/src/components/RestoreModal.tsx` (Created)
- `web/src/components/FileExplorer.tsx` (Modified)
- `web/src/App.tsx` (Modified)
- `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json` (Modified)
- `server/internal/webui/dist/*` (Rebuilt embedded Web UI bundle)
- `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `README.md` (Modified)
- `dev_logs/2026-11-21_web_ui_batch_restore_and_adb_push.md` (Created)

## 4. Verification & Test Results
- **i18n Locale Parity Check**: Node verification script confirmed all 8 files in `web/src/i18n/` parse cleanly with 330 matching keys and zero missing/extra entries.
- **Web UI TypeScript & Production Build**: `cd web && npm run build` (`tsc --noEmit && vite build`) exited `0`, bundling assets into `server/internal/webui/dist/`.
- **Go Full Test Suite**: `cd server && go test -count=1 ./...` passed across all 8 testable packages:
  - `driodshadow/server/internal/adb` (`ok`, `1.177s`)
  - `driodshadow/server/internal/api` (`ok`, `2.000s`)
  - `driodshadow/server/internal/chunker` (`ok`, `2.047s`)
  - `driodshadow/server/internal/crypto` (`ok`, `2.637s`)
  - `driodshadow/server/internal/launcher` (`ok`, `3.195s`)
  - `driodshadow/server/internal/repo` (`ok`, `5.019s`)
  - `driodshadow/server/internal/tlsauth` (`ok`, `3.838s`)
  - `driodshadow/server/internal/webui` (`ok`, `4.371s`)

## 5. Follow-up / Known Limitations
- Because `adb push` transfers standalone files rather than an entire stream, each pushed file is briefly decrypted to a local OS temp file and deleted immediately after the push completes (`server/internal/adb/restore.go`).
- Overwriting protected Android system-owned directories (such as `Android/data` or `Android/obb`) on Android 11+ non-root devices remains subject to scoped storage permissions; any failed file push is recorded in `warnings` while the remaining restore job proceeds.
- Cross-snapshot bulk restore in a single dialog remains future work; restores currently target a selected snapshot timeline entry at a time.

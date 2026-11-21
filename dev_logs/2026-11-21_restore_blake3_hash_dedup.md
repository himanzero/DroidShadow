# Dev Log: Size Pre-Filtered BLAKE3 Hash Deduplication for File Restore (Local PC & ADB)

- **Timestamp**: 2026-11-21T19:18:00+08:00
- **Author / Agent**: Antigravity

## 1. Context & Objective
Previously, file restoration in `repo.RestoreWithOptions` (local PC destination) and `adb.RestoreToDevice` (`adb push` back to phone) checked only whether a file path already existed when `conflict == "skip"`, and blindly re-decrypted/re-wrote every existing file when `conflict == "overwrite"`. Furthermore, `skip` mode could not distinguish between an identical file and a modified file sharing the same path and size.

This enhancement introduces **size pre-filtered BLAKE3 content-hash deduplication** for both local PC and ADB push restoration using the existing `FileEntry.Size` and `FileEntry.ContentHash` fields stored in every snapshot manifest.

## 2. Key Technical Decisions & Changes
- **Local PC Restore BLAKE3 Deduplication (`server/internal/repo/restore.go`)**:
  - Added `fileMatchesContentHash(filePath, expectedSize, expectedHash)` which uses `os.Stat` for a zero-cost byte-size pre-filter (`fi.Size() != expectedSize` short-circuits immediately) and streams matching-size targets through `blake3.New(32, nil)`.
  - Updated `RestoreWithOptions` so identical targets are always skipped in **both** `"skip"` and `"overwrite"` modes (eliminating redundant decryption and disk writes), while `"skip"` mode appends a conflict warning (`skipped modified local file ... (content differs)`) when an existing file's content diverges.
  - Added unit test `TestRestoreWithOptionsHashDedup` in `server/internal/repo/restore_test.go`.
- **ADB Push Restore BLAKE3 Deduplication (`server/internal/adb/client.go`, `restore.go`)**:
  - Added `Client.HashRemoteFile(ctx, serial, remotePath)` to stream existing phone files over `adb exec-out cat` into an in-memory BLAKE3 hasher without writing temporary files.
  - Updated `adb.RestoreToDevice` to scan target files in both `"skip"` and `"overwrite"` modes (`map[string]RemoteFile`). Only when a remote file exists **with the exact same byte size** does it call `HashRemoteFile`.
  - Identical remote files are skipped cleanly in both `"skip"` and `"overwrite"` modes (avoiding redundant temp decryption and USB/Wi-Fi `adb push` transfers); modified remote files record a conflict warning under `"skip"` or get overwritten under `"overwrite"`.
  - Added unit test `TestRestoreToDeviceHashDedup` in `server/internal/adb/adb_test.go`.
- **Spec Docs Synchronized**:
  - Updated `docs/ARCHITECTURE.md` and `docs/PROTOCOL.md` (English only) to document restore content-hash deduplication. (`server/internal/api/restore_handlers.go` already propagates `RestoreResult.Warnings` into `RestoreJobState` and SSE events for Web UI `RestoreModal` display.)

## 3. Files Modified / Created
- `server/internal/repo/restore.go` (Modified)
- `server/internal/repo/restore_test.go` (Modified)
- `server/internal/adb/client.go` (Modified)
- `server/internal/adb/restore.go` (Modified)
- `server/internal/adb/adb_test.go` (Modified)
- `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md` (Modified)
- `dev_logs/2026-11-21_restore_blake3_hash_dedup.md` (Created)

## 4. Verification & Test Results
- **Go Full Test Suite (`cd server && go test -count=1 ./...`)**: Passed across all 8 testable packages:
  - `driodshadow/server/internal/adb` (`ok`, `1.087s`)
  - `driodshadow/server/internal/api` (`ok`, `0.959s`)
  - `driodshadow/server/internal/chunker` (`ok`, `1.456s`)
  - `driodshadow/server/internal/crypto` (`ok`, `3.297s`)
  - `driodshadow/server/internal/launcher` (`ok`, `2.075s`)
  - `driodshadow/server/internal/repo` (`ok`, `2.574s`)
  - `driodshadow/server/internal/tlsauth` (`ok`, `3.697s`)
  - `driodshadow/server/internal/webui` (`ok`, `2.874s`)

## 5. Follow-up / Known Limitations
- Because stock Android Toybox typically ships `sha256sum`/`md5sum` without `b3sum`, phone-side hash checks stream same-name, same-size candidates through `adb exec-out cat` over USB/Wi-Fi. Files with mismatched sizes skip hashing immediately at zero extra transfer cost.

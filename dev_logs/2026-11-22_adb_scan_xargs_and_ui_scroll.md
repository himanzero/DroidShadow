# ADB Scan `xargs` Batching, SMS Type Filter, and FileExplorer Scrollable Lazy Rendering

## 1. Timestamp & Author / Agent

- **Timestamp**: 2026-11-22 10:00 (UTC+8)
- **Author / Agents**: DriodShadow Swarm (`server-web-sse`, `verifier`, `coordinator`)

---

## 2. Context & Motivation

Real-device testing on OPPO / ColorOS revealed three usability and reliability issues:
1. **`ScanRemoteFiles` `Argument list too long` (`server/internal/adb/client.go`)**: Running `find <dir> -type f -exec stat -c '%s %Y %a %n' {} +` on directories with many files (e.g., `/sdcard/Download` with 1,164+ files) exceeded Toybox's argument list limit (`find: exec stat: Argument list too long`), silently dropping files from ADB incremental scans.
2. **SMS Type Filtering (`web/src/components/StructuredViewer.tsx`)**: Large SMS archives mixed received (`inbox`) and sent (`sent`) messages with no quick filter, making it difficult to inspect sent messages.
3. **FileExplorer Scroll Performance (`web/src/components/FileExplorer.tsx`)**: Directories with thousands of files rendered all table rows at once without a bounded scroll container or sticky table header.

---

## 3. Technical Decisions Made

1. **Batched `xargs -0 -n 100 stat` in `ScanRemoteFiles` (`server/internal/adb/client.go`)**:
   - Replaced `find %s -type f -exec stat -c '%%s %%Y %%a %%n' {} +` with `find %s -type f -print0 | xargs -0 -n 100 stat -c '%%s %%Y %%a %%n'` (verified on real OPPO/ColorOS `toybox`).
   - Updated warning collection to always capture non-empty `stderr` lines even when `xargs` exits `0` after `find` logs `Permission denied` on restricted subdirectories, while continuing to tolerate partial non-zero exits when `stdout` is non-empty.
2. **SMS `all` / `inbox` / `sent` Filter Pills (`web/src/components/StructuredViewer.tsx`, `web/src/i18n/*.json`)**:
   - Added `smsTypeFilter` state (`'all' | 'inbox' | 'sent'`, default `'all'`), resetting `visibleLimit` to `200` on filter change and resetting the filter on snapshot switch.
   - Computed per-category counts from `smsList`, combined type filtering with `appSearch` in `filteredSms`, and rendered localized count-labeled filter buttons across all 8 locales (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`).
3. **FileExplorer Bounded Scroll + Lazy Rendering (`web/src/components/FileExplorer.tsx`, `web/src/styles/editorial.css`)**:
   - Added `visibleLimit` starting at `200`, incrementing by `200` when scrolled within `240px` of the bottom, and resetting to `200` on `snapshot?.id`, `currentDir`, `search`, or `filterMode` changes.
   - Sliced rendered folders/files to `visibleLimit` while keeping `visibleKeys` select-all behavior intact for the active view.
   - Styled `.file-table-wrap` with `max-height: 60vh; overflow-y: auto` and made `.file-table th` sticky (`position: sticky; top: 0; z-index: 2; background: var(--surface-elevated)`).

---

## 4. Files Created or Modified

### Go Server (`server/`)
- **Modified**:
  - `server/internal/adb/client.go`
  - `server/internal/adb/adb_test.go`
  - `server/internal/webui/dist/` (rebuilt embedded Web UI assets)

### Web UI (`web/`)
- **Modified**:
  - `web/src/components/StructuredViewer.tsx`
  - `web/src/components/FileExplorer.tsx`
  - `web/src/styles/editorial.css`
  - `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`

### Dev Logs (`dev_logs/`)
- **Created**:
  - `dev_logs/2026-11-22_adb_scan_xargs_and_ui_scroll.md`

---

## 5. Verification & Testing Results

Independently audited and verified by `@verifier` (board posts #16, #17):
- `cd server && go test -count=1 ./...`: **All 8 packages PASS**, including the new `TestScanRemoteFilesUsesXargsBatchedStat` verifying exact `-print0 | xargs -0 -n 100 stat` command formatting and `stderr` warning preservation on both exit `0` and partial-error exits.
- `cd web && npm run build` (`tsc --noEmit && vite build`): **Built cleanly with 0 errors** (~476–488ms), updating `server/internal/webui/dist/`.
- Verified full 8-locale i18n parity for `structured.smsFilterAll`, `structured.smsFilterInbox`, and `structured.smsFilterSent` with zero hardcoded strings.

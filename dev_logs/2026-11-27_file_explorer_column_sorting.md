# Dev Log: Snapshot File Explorer Column Sorting

- **Timestamp**: 2026-11-27T22:34:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Users browsing large snapshot file trees need to quickly locate specific files—such as the largest files, most recently modified files, or 0-byte files—without manually scanning or filtering every directory. Previously, `FileExplorer` rendered files in raw manifest order and only sorted folder names alphabetically.

## Technical Decisions Made
- **Sortable Columns & Default Order**: Added ascending/descending sorting across all four data columns (`name`, `size`, `modified`, `chunks`), defaulting to `modified` descending (`mtime_ns` descending) so recently modified files appear first.
- **Intuitive Initial Sort Direction**: Clicking an inactive column sets `asc` for `name` (A → Z, numeric-aware `localeCompare`) and `desc` for `size`, `modified`, and `chunks` (largest / newest / most chunks first); clicking the active column toggles between `asc` and `desc`.
- **Folder & File Grouping**: Kept folders grouped above files in directory mode. When sorting by `name`, folders follow the active direction; when sorting by `size`, folders sort by item count (`count`) with a name tie-breaker; otherwise folders remain sorted alphabetically by name.
- **Lazy-Render Window Reset & Accessibility**: Reset `visibleLimit` to `200` on sort changes so the top of the newly sorted list is immediately visible, and added `aria-sort` on `<th>` elements plus localized `files.sortBy` button labels.

## Files Created or Modified
- `web/src/components/FileExplorer.tsx`: Added `SortKey`/`SortDir` state, `compareFileEntries` comparator, folder/file sorting in `useMemo`, and interactive sortable table headers.
- `web/src/components/Icons.tsx`: Added `SortIcon` (neutral dual-chevron when inactive, directional chevron when active).
- `web/src/styles/editorial.css`: Added `.file-sort-btn` styles for header buttons, active accent icon state, and keyboard focus ring.
- `web/src/i18n/en.json`, `web/src/i18n/zh-Hans.json`: Added `files.sortBy` translation key.
- `server/internal/webui/dist/*`: Rebuilt production Web UI bundle via `npm run build`.
- `docs/ARCHITECTURE.md`: Synced the File Explorer spec to document ascending/descending column sorting (name, size, modified time descending by default, chunks).
- `.agents/rules/development_rules.md`, `.agents/skills/driodshadow_dev_guide/SKILL.md`: Added mandatory spec docs synchronization gate (`docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `README.md`, `key_decisions/`) before concluding tasks or proposing commits.

## Verification & Testing Results
- Ran `cd web && npm run build` (`tsc --noEmit && vite build`): passed with 0 errors.
- Ran `cd server && go test ./internal/webui/...` and `git status` to confirm embedded assets and clean working tree.

# Dev Log: Split Structured Tab into Personal Data, App Inventory, and Device Info

- **Timestamp**: 2026-11-21T23:40:30+08:00
- **Author / Agent**: Antigravity

## 1. Context & Objective
Previously, personal datasets (`contacts`, `sms`, `call_logs`, `calendar`), `installed_apps`, and `device_info` were all grouped under a single "Apps & Device" workspace tab, mixing personal-data backup/restore workflows with static device diagnostics. Splitting them into three dedicated top-level workspace categories clarifies navigation and keeps each view focused.

## 2. Key Technical Decisions & Changes
- **Top-Level Tab Split (`web/src/App.tsx`, `Icons.tsx`)**:
  - Updated `WorkspaceTab` to `'files' | 'personal' | 'apps' | 'device' | 'diagnostics'`.
  - Added `UsersIcon` and `GridIcon` in `Icons.tsx`, and rendered 5 clean top-level tabs in `.tabs-bar`.
- **Mode-Scoped `StructuredViewer` (`web/src/components/StructuredViewer.tsx`)**:
  - Added `mode?: 'all' | 'personal' | 'apps' | 'device'` (`default: 'all'`).
  - Scoped `visibleDatasetKeys`, default tab selection (`contacts` for `personal`, `installed_apps` for `apps`, `device_info` for `device`), mode-specific empty messages, and suppressed redundant dataset switcher chips in single-dataset `apps`/`device` modes.
  - Restricted Companion restore controls exclusively to `personal` (and `all`) views.
  - Top-aligned card selection checkboxes (`alignItems: 'flex-start'`, `marginTop: 3`, `flexShrink: 0`) on Contacts, Call Logs, and Calendar cards so multi-line titles align cleanly with the checkbox on the first line.
- **8-Locale i18n & Spec Docs**:
  - Added `tabs.personal`, `tabs.apps`, `tabs.device`, `structured.emptyPersonal`, `structured.emptyApps`, and `structured.emptyDevice` across all 8 locale files (`356` keys each) and rebuilt `server/internal/webui/dist/`.
  - Synced `docs/ARCHITECTURE.md` and `README.md`.

## 3. Files Modified / Created
- `web/src/components/Icons.tsx` (Modified)
- `web/src/components/StructuredViewer.tsx` (Modified)
- `web/src/App.tsx` (Modified)
- `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json` (Modified)
- `server/internal/webui/dist/*` (Rebuilt embedded Web UI bundle)
- `docs/ARCHITECTURE.md`, `README.md` (Modified)
- `dev_logs/2026-11-21_split_top_level_workspace_tabs.md` (Created)

## 4. Verification & Test Results
- **8-Locale Key Parity Check**: All 8 JSON catalogs share identical `356` keys.
- **Web UI Build**: `cd web && npm run build` (`tsc --noEmit && vite build`) exited `0` (`514ms`).
- **Go Embedded WebUI Test**: `cd server && go test -count=1 ./internal/webui/...` passed (`0.698s`).

## 5. Follow-up / Known Limitations
- None.

# Dev Log: Fix Long Email / URL Overflow in Contact Cards and Detail Rows

- **Timestamp**: 2026-11-21T23:30:15+08:00
- **Author / Agent**: Antigravity

## 1. Context & Objective
Long email addresses or URLs inside `.tag-chip` badges or `.kv-row` cells in `StructuredViewer` could overflow `.app-item` grid cards or compress left-hand field labels inside the contact detail `<dialog>`, because `.app-item` lacked `min-width: 0` in CSS Grid and `.tag-chip` enforced `white-space: nowrap`.

## 2. Key Technical Decisions & Changes
- **`web/src/styles/editorial.css`**:
  - Added `min-width: 0; overflow-wrap: anywhere;` to `.app-item` so CSS Grid cards never expand past their track width.
  - Replaced `white-space: nowrap` on `.tag-chip` with `max-width: 100%; overflow-wrap: anywhere; word-break: break-word;` so short badges stay single-line while oversized emails/URLs wrap cleanly inside their border.
  - Added `min-width: 0` to `.kv-row`, `flex-shrink: 0` on `.kv-row > :first-child`, and `min-width: 0; overflow-wrap: anywhere; word-break: break-word;` on `.kv-row > :last-child` so long values never squash labels.
- **`web/src/components/StructuredViewer.tsx`**:
  - Replaced the unstyled legacy `className="preview-dialog"` on the Contact Detail `<dialog>` with `className="ds-dialog"` (inheriting blurred backdrop, hairline-strong border, `16px` radius, elevated shadow, and open-scale transitions).
  - Structured the contact modal cleanly into `.dialog-head` (with subtitle) and `.dialog-body` (elevated `.kv-list` card + `flex: 1; minWidth: 0` value containers + aligned action footer).
- Rebuilt embedded Web UI assets into `server/internal/webui/dist/`.

## 3. Files Modified / Created
- `web/src/styles/editorial.css` (Modified)
- `web/src/components/StructuredViewer.tsx` (Modified)
- `server/internal/webui/dist/*` (Rebuilt embedded Web UI bundle)
- `dev_logs/2026-11-21_fix_contact_card_overflow.md` (Created)

## 4. Verification & Test Results
- **Web UI Build**: `cd web && npm run build` (`tsc --noEmit && vite build`) exited `0`.
- **Go Embedded WebUI Test**: `cd server && go test -count=1 ./internal/webui/...` passed.

## 5. Follow-up / Known Limitations
- None.

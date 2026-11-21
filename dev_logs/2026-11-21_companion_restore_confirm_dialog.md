# Dev Log: Web UI Confirmation Dialog for Companion Personal Data Restore

- **Timestamp**: 2026-11-21T23:14:40+08:00
- **Author / Agent**: Antigravity

## 1. Context & Objective
Clicking "Restore Current Dataset to Phone" or "Restore All Personal Data to Phone" in `StructuredViewer` previously invoked `POST /api/v1/adb/restore-companion` immediately without an on-screen explanation or confirmation step. Adding a confirmation modal prevents accidental taps and clearly communicates target device, source snapshot, selected datasets, deduplication guarantees, and temporary Default SMS App requirements before launching Companion on Android.

## 2. Key Technical Decisions & Changes
- **Confirmation Modal (`web/src/components/StructuredViewer.tsx`)**:
  - Added `pendingRestoreKinds` state and a native top-layer `<dialog className="ds-dialog">` bound to `restoreConfirmDialogRef`.
  - Updated both toolbar restore buttons to stage `pendingRestoreKinds` instead of immediately triggering `triggerCompanionRestore`.
  - Moved Companion restore controls out of the dataset/search `.toolbar` into a dedicated, balanced secondary action bar showing live ADB device readiness (`LiquidDot`) on the left and equal-height `.editorial-btn` restore buttons on the right (eliminating toolbar overcrowding, primary-pill height/radius mismatch, and duplicate "Connect phone via ADB first" labels).
  - Displayed target Android device + serial, source snapshot short hash, chip badges for pre-selected datasets, a deduplication/no-wipe reassurance banner, and a conditional warning banner whenever `sms` is included (explaining the temporary Default SMS App role step).
- **8-Locale Translations (`web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`)**:
  - Added 9 new `structured.restoreConfirm*` keys across all 8 locale files (totaling 345 keys each) and rebuilt the embedded Web UI into `server/internal/webui/dist/`.

## 3. Files Modified / Created
- `web/src/components/StructuredViewer.tsx` (Modified)
- `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json` (Modified)
- `server/internal/webui/dist/*` (Rebuilt embedded Web UI bundle)
- `dev_logs/2026-11-21_companion_restore_confirm_dialog.md` (Created)

## 4. Verification & Test Results
- **8-Locale Key Parity Check**: Verified all 8 JSON catalogs share identical `345` keys with zero missing/extra entries.
- **Web UI Build**: `cd web && npm run build` (`tsc --noEmit && vite build`) exited `0` (`488ms`).
- **Go Embedded WebUI Test**: `cd server && go test -count=1 ./internal/webui/...` passed (`0.997s`).

## 5. Follow-up / Known Limitations
- Confirmation dialog triggers Companion on the selected ready ADB device (`readyDevice`); multi-device selection continues to use the active ready device surfaced in the Web UI.

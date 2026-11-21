# Dev Log: Developer Mode & USB Debugging Setup Guide Modal

- **Timestamp**: 2026-11-21T10:21:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Previously, clicking the Vault Shield emblem button (`.vault-emblem-btn`) inside `VaultStage.tsx` only played a tactile bounce/sparkle animation with no functional outcome. Users asked to turn it into an actionable connection guide modal explaining how to enable Developer Options and USB Debugging on Android (especially OPPO / ColorOS devices such as Find X6 Pro) and clarifying current Wi-Fi Debugging support.

## Technical Decisions Made
- **Native Top-Layer Setup Modal (`web/src/components/SetupGuideModal.tsx`)**: Built with a native `<dialog className="ds-dialog ds-dialog-guide">` synced via `showModal()`/`close()` and supporting Escape, backdrop click, close icon, and primary Done button dismissal.
  - Displays a live ADB connection status banner (device ready, unauthorized RSA prompt, or missing `adb` binary).
  - Provides accessible `role="tablist"` switching between **OPPO / ColorOS** (highlighting ColorOS-specific `Disable permission monitoring`) and **General Android** (with HyperOS / MIUI callouts) across 3 numbered step cards.
  - Includes a **Wireless Debugging (Wi-Fi ADB, Android 11+)** callout card clarifying that `server/internal/adb` (`adb devices -l` + `adb -s <serial>`) already supports devices connected via `adb pair` / `adb connect` over LAN, accompanied by a one-click command copy button.
- **VaultStage Triggers (`web/src/components/VaultStage.tsx`)**:
  - Wired `.vault-emblem-btn` click to trigger the tactile bounce animation and open `SetupGuideModal`, adding a subtle `.vault-emblem-hint` caption and localized `aria-label`/`title`.
  - Made the `noUsbDevice`, `deviceUnauthorized`, and `adbUnavailable` footer status pills clickable buttons (`.pill-badge-btn`) that open the same guide modal.
  - Mounted `<SetupGuideModal />` outside `<EditorialCard>` in a React fragment so card mouse-tilt handlers and `overflow: hidden` never interfere with the dialog.
- **Full Bilingual i18n (`web/src/i18n/en.json`, `web/src/i18n/zh-Hans.json`)**: Added 34 new localized keys (`stage.emblemGuide*`, `guide.*`) with verified 100% key parity (195 keys each).

## Files Created or Modified
- `web/src/components/Icons.tsx` (Modified: added `WifiIcon`)
- `web/src/components/SetupGuideModal.tsx` (Created)
- `web/src/components/VaultStage.tsx` (Modified: wired shield button, hint label, clickable unready pills, and modal)
- `web/src/styles/editorial.css` (Modified: added `.pill-badge-btn`, `.vault-emblem-wrap`, `.vault-emblem-hint`, and `.guide-*` styles)
- `web/src/i18n/en.json`, `web/src/i18n/zh-Hans.json` (Modified: added guide & trigger strings, 195 keys total)
- `server/internal/webui/dist/*` (Rebuilt embedded assets)
- `dev_logs/2026-11-21_usb_setup_guide_modal.md` (Created)

## Verification & Testing Results
- i18n parity check (`en.json` vs `zh-Hans.json`): 195 keys in both files, 100% key parity confirmed.
- `npm run typecheck && npm run build`: Passed cleanly (`index.html` 1.81 kB, CSS 18.78 kB / 4.59 kB gzip, JS 303.38 kB / 91.87 kB gzip).
- `go vet ./...` & `go test -count=1 -race ./...`: All 7 Go packages (`adb`, `api`, `chunker`, `crypto`, `launcher`, `repo`, `webui`) passed with zero race warnings.

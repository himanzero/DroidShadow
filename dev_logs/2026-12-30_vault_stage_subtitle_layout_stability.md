# 2026-12-30: Stabilize VaultStage Syncing Subtitle Layout Across All 8 Locales

## Context
During live ADB backups in the Web UI (`VaultStage`), the syncing subtitle (e.g., `Zero-temp-disk FastCDC streaming over Wi-Fi ADB (97/708).` in `en`, and similarly long strings in `fr`, `es`, `ja`, `ko`, and `zh-*`) was rendered inside a flex column squeezed beside the `76px` shield emblem without `flex: 1; min-width: 0` or `font-variant-numeric: tabular-nums`. Because proportional digits (`1` vs `8`) and 2→3→4 digit transitions pushed the line across the 1-line/2-line wrap boundary on every file tick, the subtitle and progress bar below visibly bounced up and down during backup.

## Key Changes
- **Full-Width Subtitle Placement (`web/src/components/VaultStage.tsx`, `web/src/styles/editorial.css`)**:
  - Added `.vault-stage-body` (`min-width: 0`) and `.vault-stage-copy` (`flex: 1; min-width: 0`) so flex children never distort sibling widths.
  - Moved `<p className="vault-subtitle vault-stage-subtitle">` directly below `.vault-stage-top` so it spans the full card width across all 8 locales (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`), eliminating premature wrapping next to the emblem.
  - Applied `font-variant-numeric: tabular-nums` on `.vault-stage-subtitle` and the `phaseText` progress span so changing counters never oscillate line width, plus `.vault-stage-subtitle--live` (`min-height: calc(1.55em * 2)`) during active sync so narrow viewports experience zero vertical layout shift even when wrapping.
- **Embedded Web UI & Roadmap**: Rebuilt `server/internal/webui/dist/` and recorded the quick fix in `docs/ROADMAP.md`.

## Files Touched
- `web/src/components/VaultStage.tsx`
- `web/src/styles/editorial.css`
- `server/internal/webui/dist/*`
- `docs/ROADMAP.md`

## Verification
- `cd web && npm run typecheck && npm run build` — PASS
- Web 8-locale JSON key parity check — PASS
- `cd server && go test ./internal/webui ./internal/api && go build -o /dev/null ./cmd/droidshadow` — PASS

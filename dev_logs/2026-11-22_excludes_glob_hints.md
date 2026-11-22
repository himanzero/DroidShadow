# Glob Wildcard Syntax Guide & Regex Misinput Hint in ExcludesModal

- **Timestamp**: 2026-11-22T22:24:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

Because ADB exclude matching (`path.Match` in `server/internal/adb/client.go`) uses shell-style Glob wildcards rather than regular expressions, users accustomed to regex needed clear inline guidance and a gentle warning if they typed regex-specific tokens (`^`, `$`, `.*`, `.+`, `\.`).

## Technical Decisions Made

- **Collapsible Glob Syntax Guide & Regex Detection (`web/src/components/ExcludesModal.tsx`)**:
  - Added a collapsible `Glob Syntax Guide` toggle explaining directory exclusions (`Android/data`), `*`, `[...]`, `?`, and clarifying that regex is not used.
  - Added live input detection (`LOOKS_LIKE_REGEX_RE`) to display a non-blocking amber hint when regex tokens are typed.
- **i18n & Embedded Assets**:
  - Added localized strings across all 8 `web/src/i18n/*.json` files and rebuilt `server/internal/webui/dist/`.

## Files Created or Modified

- `web/src/components/ExcludesModal.tsx`
- `web/src/i18n/*.json` (8 locales)
- `server/internal/webui/dist/`
- `dev_logs/2026-11-22_excludes_glob_hints.md`

## Verification & Testing Results

- `cd web && npm run build`: `tsc --noEmit` and `vite build` succeeded cleanly.
- `cd server && go test ./internal/webui/...`: passed.

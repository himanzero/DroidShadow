# Dev Log: Project Initialization & Architecture Baseline

- **Timestamp**: 2026-11-20T22:10:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Initialize the `DriodShadow` open-source project to provide a non-root, cross-platform, full-scope incremental backup solution from Android (e.g., Oppo Find X6 Pro / ColorOS) to PC (macOS / Windows / Linux).

## Technical Decisions Made
- **Non-Root First**: Target `/sdcard` full file tree, Contacts/SMS/Call Logs/Calendar via `ContentResolver`, and installed app metadata (excluding APKs). Leave Shizuku (`Android/data` & `Android/obb`) and PC external directory hooks as optional extensions.
- **Tech Stack**: Go for the PC server (single binary + FastCDC + Zstd + AES-GCM + HTTP/TLS), TypeScript + Vite/React for the embedded Web UI, and Kotlin for the Android companion app.
- **Project Engineering Standards**: Adopted `dev_logs/`, `key_decisions/`, i18n rules, temp-file cleanup hygiene, and strict no-auto-commit workflow adapted from `app-mac-sleep-control`.

## Files Created or Modified
- `.gitignore`
- `README.md`
- `docs/ARCHITECTURE.md`
- `docs/PROTOCOL.md`
- `.agents/skills/driodshadow_dev_guide/SKILL.md`
- `.agents/rules/development_rules.md`

## Verification & Testing Results
- Documentation and project skill scaffolding only; no build or runtime tests executed yet (`go` and `adb` are not yet installed in the local environment).

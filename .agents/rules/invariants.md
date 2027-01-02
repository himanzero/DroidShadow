# Project Invariants (DroidShadow)

Project-specific hard rules for every session. Generic SpecGate governance (modes, Commit Body, workers, never auto-commit) lives in plugin `AGENTS.md`; build/verification gates, Versioning SSOT, locale lists, and UI/platform craft live in `.agents/skills/project-playbook/SKILL.md`.

## 1. Project Hard Boundaries
- **English-Only Engineering Repo**: Code, comments, `docs/`, `.agents/`, `key_decisions/`, and git commit messages must be in English (localized `README.<lang>.md` mirrors are maintained alongside `README.md`).
- **No Hardcoded UI Strings**: Route every user-visible string in `web/` and `android/` through i18n across all 8 active locales (see `project-playbook/SKILL.md` §3).
- **Security & Trust Scope**: Never weaken `docs/SECURITY_BOUNDARIES.md` (strict hardware-serial exact matching, loopback/mTLS gates, `/sdcard/DroidShadow_TestRestore/` cleanup whitelist, zero plaintext PII on disk, zero runtime `dl.google.com` ADB downloads).
- **Zero Scratch or Secret Residue**: Never stage credentials, temporary scripts, `*.shadowrepo/` test vaults, or unused build/cache artifacts.

## 2. Project-Specific Guardrails
- **Zero-Dependency Single Binary**: Keep `server/` pure Go (zero CGo, embedded Web UI via `go:embed`) and `macos/` pure Swift/AppKit (zero third-party packages).
- **Non-Root Stock Android & Wired USB Invariant**: Never rely on root (`su`), unlocked bootloaders, or OEM private DB bypasses; physical USB ADB backups must remain 100% wired (`exec-out`, zero temp disk).
- **Cross-Language Chunking Parity**: Keep Go (`server/internal/chunker`) and Kotlin (`android/`) byte-for-byte identical for Gear-table FastCDC (`droidshadow-fastcdc-gear-v1`) and BLAKE3.

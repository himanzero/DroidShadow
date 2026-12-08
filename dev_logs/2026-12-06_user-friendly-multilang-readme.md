# Dev Log: User-Friendly Multi-Language README Overhaul

- **Timestamp**: 2026-12-06T17:04:30+08:00
- **Author / Agent**: Antigravity (User-requested documentation overhaul)

## Context & Motivation
The previous `README.md` was written from a developer/engineering perspective, leading with cryptographic/chunking internals (`FastCDC`, `BLAKE3`, `Argon2id`, `mTLS X.509`), source build instructions, and CLI commands. End users downloading prebuilt GitHub Release archives lacked clear guidance on:
1. What files are inside each platform's release archive and which executable to launch.
2. What capabilities work in PC-only mode (without installing the Android Companion App).
3. The exact differences between PC-initiated ADB backup, Android-initiated wireless `mTLS` backup, and Android-initiated "Trigger PC ADB Backup".

Per explicit user request, the README was restructured into a user-first "inverted pyramid" layout and localized into four languages at the repository root: English (`README.md`), Simplified Chinese (`README.zh-CN.md`), Japanese (`README.ja.md`), and French (`README.fr.md`).

## Technical Decisions Made
- Placed all four language files in the repository root (`README.md`, `README.zh-CN.md`, `README.ja.md`, `README.fr.md`) with a unified top language-switcher bar so all relative links (`docs/assets/*`, `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `LICENSE`) remain identical across translations.
- Moved CLI usage, source build steps, and repository/architecture details into collapsible `<details>` sections at the bottom so power users and developers still have full access without overwhelming first-time users.
- Removed the CLI-only `backup-dir` mention from the PC-only Web UI overview across all 4 READMEs (2026-12-08) to avoid confusing end users, keeping `backup-dir` documented inside the collapsible CLI section.
- Added explicit release package contents tables aligned with `.github/workflows/release.yml` and a 3-way comparison table for backup modes.

## Files Created or Modified
- `README.md` (overhauled English primary README)
- `README.zh-CN.md` (new Simplified Chinese README)
- `README.ja.md` (new Japanese README)
- `README.fr.md` (new French README)
- `dev_logs/2026-12-06_user-friendly-multilang-readme.md` (this log)

## Verification & Testing Results
- Verified all referenced asset paths (`docs/assets/social-preview.png`, `docs/assets/android-companion.png`, `docs/assets/webui-twilight.png`, `docs/assets/webui-pearl.png`), documentation links (`docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `LICENSE`), and release archive contents against `.github/workflows/release.yml`.
- Checked `git status` to confirm no temporary or scratch files remain.

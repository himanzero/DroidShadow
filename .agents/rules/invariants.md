# Project Invariants (DroidShadow)

Non-negotiable rules for every session. For build/test commands, locale lists, UI standards, and doc-sync steps, read `.agents/skills/project-playbook/SKILL.md`.

## 1. Hard Boundaries
- **English-Only Engineering Repo**: Code, comments, `docs/`, `.agents/`, `key_decisions/`, `dev_logs/`, and git commit messages must be in English (localized `README.<lang>.md` mirrors are maintained alongside `README.md`).
- **No Hardcoded UI Strings**: Route every user-visible string in `web/` and `android/` through i18n across all 8 active locales (see `project-playbook`).
- **Security & Trust Scope**: Never weaken `docs/SECURITY_BOUNDARIES.md` (strict hardware-serial exact matching, loopback/mTLS gates, `/sdcard/DroidShadow_TestRestore/` cleanup whitelist, zero plaintext PII on disk, zero runtime `dl.google.com` ADB downloads).
- **Zero Scratch Residue**: Delete temporary scripts, `*.shadowrepo/` test vaults, and unused artifacts before finishing.

## 2. Spec, Plan & History Discipline
- **Session Orientation**: Read `docs/ROADMAP.md` at the start of a new session to align on active focus, open blockers, and next actions.
- **Living Truth**: Keep `docs/ARCHITECTURE.md` under 150 lines (map only, no bugfix prose/TODOs) and `docs/ROADMAP.md` under 100 lines (overwrite in place as milestones progress). Update or supersede `key_decisions/` in place and keep `key_decisions/INDEX.md` synced.
- **Structured Commit Bodies**: Record non-trivial rationale directly in the Git Commit Body (`Why:`, optional `Trade-offs:`, `Verified:`). Keep `dev_logs/` strictly optional for historical or non-code investigations.

## 3. Mandatory Pre-Commit Gate (Never Auto-Commit)
Never run `git commit` automatically. Before reporting completion or proposing a commit, verify all gates:
1. Applicable checks in `docs/VERIFICATION.md` pass.
2. Affected specs (`docs/ARCHITECTURE.md`, `docs/ROADMAP.md`, `docs/SECURITY_BOUNDARIES.md`, `docs/PROTOCOL.md`, `docs/VERIFICATION.md`, `key_decisions/`, `README.md` and localized mirrors at PR/release) are synced.
3. Non-trivial commits include `Why:` and `Verified:` in the Commit Body (SpecGate `mode=full`: run `spec-security-verifier` on `RiskFlags`, `spec-doc-sync-auditor` on PR/release/API changes).
4. `git status` shows zero scratch or unintended files.

Ask the user for confirmation, propose an English structured Conventional Commit message, and commit only after approval.

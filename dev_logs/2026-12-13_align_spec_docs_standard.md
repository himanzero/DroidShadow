# Align Spec Docs with Tier-2 Project Spec Standard (`2026-12-13`)

- **Scope / Version**: Repository specifications, `.agents/` rules & skills, `docs/`, `key_decisions/`, `README*.md`
- **Context**: Eliminated rule/skill duplication between `.agents/rules/development_rules.md` and `.agents/skills/droidshadow_dev_guide/SKILL.md`, fixed stale Android locale counts (2 -> 8 locales), distilled `docs/ARCHITECTURE.md` back into a `< 150`-line system map, and elevated security invariants and verification commands into dedicated Tier-2 specs.
- **Key Changes**:
  - Replaced `.agents/rules/development_rules.md` with `.agents/rules/invariants.md` (`< 40` lines, always-on boundaries and 4-gate pre-commit rule only).
  - Replaced `.agents/skills/droidshadow_dev_guide/SKILL.md` with `.agents/skills/project-playbook/SKILL.md` (single source of truth for 8-locale Web/Android i18n, build/test commands, Prism Dopamine UI/haptics, ADB packaging, and doc-sync workflow).
  - Refactored `docs/ARCHITECTURE.md` into a concise `< 150`-line module responsibility map and on-disk state overview.
  - Added `docs/SECURITY_BOUNDARIES.md` consolidating trust zones, cryptographic/identity invariants, endpoint/sandbox guardrails, fail-safe defaults, and zero-disk verification drills.
  - Added `docs/VERIFICATION.md` with canonical Go, Web, Android, macOS, 8-locale parity, and restore-drill verification gates.
  - Added `key_decisions/INDEX.md`, clarified superseded status notes in `key_decisions/web_ui_and_i18n.md`, and updated doc cross-links across `README.md`, `README.zh-CN.md`, `README.ja.md`, and `README.fr.md`.
- **Files Touched**: `.agents/rules/invariants.md`, `.agents/skills/project-playbook/SKILL.md`, `docs/ARCHITECTURE.md`, `docs/SECURITY_BOUNDARIES.md`, `docs/VERIFICATION.md`, `key_decisions/INDEX.md`, `key_decisions/web_ui_and_i18n.md`, `README*.md`, `dev_logs/2026-12-13_align_spec_docs_standard.md` (removed old `development_rules.md` and `droidshadow_dev_guide/`).
- **Verification**: Confirmed line budgets (`invariants.md < 40`, `ARCHITECTURE.md < 150`), verified all internal Markdown links resolve on disk, verified 8-locale Web key parity, and confirmed clean `git status` with zero scratch residue.

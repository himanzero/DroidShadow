# Add Active Roadmap Spec (`docs/ROADMAP.md`) (`2026-12-13`)

- **Scope / Version**: `DroidShadow` Tier-2 spec update (`docs/ROADMAP.md`, `docs/ARCHITECTURE.md`, `.agents/`, `docs/VERIFICATION.md`, `README*.md`)
- **Context**: Aligned `DroidShadow` with the updated `project-spec-standard` requirement to separate living cross-session execution plans (`docs/ROADMAP.md`, `< 100` lines) from the current-state system map (`docs/ARCHITECTURE.md`).
- **Key Changes**:
  - Created `docs/ROADMAP.md` (`< 100` lines) scoping Stage 2 (Optional Shizuku integration for `Android/data` & `Android/obb`) and Stage 3 (Native Windows & Linux system tray wrappers) per `README.md`, with open architectural decisions, exit criteria, and next immediate actions.
  - Removed the inline `Open Roadmap` TODO section from `docs/ARCHITECTURE.md` and linked `docs/ROADMAP.md`.
  - Updated `.agents/rules/invariants.md`, `.agents/skills/project-playbook/SKILL.md`, `docs/VERIFICATION.md`, and all 4 `README*.md` files to include `docs/ROADMAP.md`.
- **Files Touched**: `docs/ROADMAP.md`, `docs/ARCHITECTURE.md`, `docs/VERIFICATION.md`, `.agents/rules/invariants.md`, `.agents/skills/project-playbook/SKILL.md`, `README*.md`, `dev_logs/2026-12-13_add_active_roadmap_spec.md`.
- **Verification**: Verified line budgets (`invariants.md < 40`, `ARCHITECTURE.md < 150`, `ROADMAP.md < 100`), all relative Markdown links, and clean `git status`.

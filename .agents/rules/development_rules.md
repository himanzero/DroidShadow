# Project Development Rules for DriodShadow

These rules must be followed for all development tasks in this repository:

1. **i18n Standards**:
   - Never hardcode user-visible strings in `web/` or `android/`. Maintain `en` (default fallback) and `zh-Hans` (`values-zh-rCN`) locales.

2. **Language Standards**:
   - `README.md`, code, comments, git commit messages, `.agents/`, `dev_logs/`, and `key_decisions/` must be in **English** (`README.md` must be English-only).
   - Detailed design docs under `docs/` must be in **Simplified Chinese**.

3. **Development Logs (`dev_logs/`)**:
   - Document key development steps and architectural updates under `dev_logs/YYYY-MM-DD_<topic>.md`.

4. **Key Decisions (`key_decisions/`)**:
   - Maintain module-by-module architectural decisions and trade-offs under `key_decisions/<module>.md`.

5. **Temporary File Hygiene**:
   - Delete scratch files, temporary test repositories, and unreferenced artifacts before finishing a task; verify with `git status`.

6. **Strict Git Commit Workflow (NEVER Auto-Commit)**:
   - Never run `git commit` automatically. Ask the user, propose an English Conventional Commit message, and commit only after confirmation.

7. **Dopamine Micro-Interactions & Tactile Feedback**:
   - Both `web/` and `android/` UIs should follow "Quiet Luxury" dopamine micro-interaction standards: semantic haptic channels on Android (`tap`, `snap`, `toggle`, `success`), spring squash-and-rebound physics, liquid ripple status indicators, staggered Bento card reveals (`25–30ms`), interruptible transitions, and `prefers-reduced-motion` / system animator-scale compliance.

---
name: driodshadow_dev_guide
description: >-
  Project development guide and engineering standards for DriodShadow. Enforces multi-platform i18n
  standards (Web UI & Android), language conventions (English for code/commits/AI-facing logs/README.md,
  Simplified Chinese for docs/), automated dev_logs/ and key_decisions/ tracking,
  temporary file cleanup hygiene, and strict git commit approval workflows (never auto-commit).
---

# DriodShadow Development Guide

This skill defines the mandatory engineering practices, localization standards, decision logging, file hygiene, and git workflows for the `DriodShadow` project (`server/` in Go, `web/` in TypeScript/React, `android/` in Kotlin).

---

## 1. UI Multi-Language & i18n Standards
- Hardcoded user-facing strings in UI components are prohibited.
- **Web UI (`web/`)**: Use structured JSON locale files (e.g., `en.json` as primary fallback, `zh-Hans.json` for Simplified Chinese) via an i18n helper (`t("key")`).
- **Android App (`android/`)**: Use standard Android resource files: `res/values/strings.xml` (English default fallback) and `res/values-zh-rCN/strings.xml` (Simplified Chinese).
- **Fallback**: Any missing key or unsupported system locale must safely fall back to English (`en`).

---

## 2. Language Standards (Code, Docs & Git)
- **Code & Comments**: All variable names, types, APIs, source code comments, and configuration comments must be written in **English**.
- **Git Commit Messages**: All commit subjects and bodies must be written in **English** (following Conventional Commits: `feat:`, `fix:`, `docs:`, `chore:`, `refactor:`).
- **AI-Facing Engineering Artifacts**: `.agents/`, `dev_logs/`, and `key_decisions/` must be written in **English** for consistent cross-session AI context.
- **Repository README (`README.md`)**: Must be written in **English only** (single-language English for open-source accessibility).
- **Other Human-Facing Project Docs (`docs/`)**: Written in **Simplified Chinese**.

---

## 3. Automated Dev Logs (`dev_logs/`)
- Record every major architectural change, protocol update, dependency addition, or milestone feature in `dev_logs/`.
- File naming convention: `dev_logs/YYYY-MM-DD_<topic>.md`.
- Required sections:
  1. **Timestamp & Author / Agent**
  2. **Context & Motivation**
  3. **Technical Decisions Made**
  4. **Files Created or Modified**
  5. **Verification & Testing Results**

---

## 4. Key Decisions Summary (`key_decisions/`)
- Maintain module-by-module Architecture Decision Records (ADRs) in `key_decisions/`:
  - `key_decisions/storage_and_fastcdc.md`: FastCDC parameters, BLAKE3 hashing, Zstd compression, AES-256-GCM encryption, and pack layout.
  - `key_decisions/transport_and_security.md`: USB ADB forwarding vs. Wi-Fi mDNS + mTLS pairing and session lifecycle.
  - `key_decisions/android_non_root_scope.md`: Non-root permission scope, incremental fingerprinting, structured exports, and optional Shizuku integration.
  - `key_decisions/web_ui_and_i18n.md`: Go `embed.FS` integration, Vite/React UI, and i18n fallback strategy.
- Each entry must document: **Status** (Accepted / Superseded), **Alternatives Considered & Why Rejected**, and **Consequences & Trade-offs**.

---

## 5. Automatic Cleanup of Temporary & Process Files
- **Zero Temporary File Residue**: Always delete scratch scripts, temporary test repositories (`*.shadowrepo/`, `/tmp/test_*`), or intermediate build clutter before finishing a task.
- **Verification**: Run `git status` before concluding a development turn to ensure no unintended artifacts remain in the working tree.

---

## 6. Strict Git Commit Workflow (NEVER Auto-Commit)
- **Zero Auto-Commit Policy**: Never run `git commit` automatically under any circumstance.
- **Three-Step Approval Protocol**:
  1. **Ask for Decision**: Summarize changes and ask the user if they want to commit.
  2. **Propose Commit Message**: Recommend clear English Conventional Commit message options.
  3. **Execute After Confirmation**: Stage and run `git commit` only after explicit user approval.

---

## 7. Dopamine UI & Micro-Interaction Standards ("Quiet Luxury" Tactile Experience)
Inspired by `SleepControl` v2.1.0, both the **Web UI (`web/`)** and **Android Companion App (`android/`)** must pair clean editorial/Bento visual restraint with physically responsive, rewarding micro-interactions:

- **Semantic Haptic Feedback (`android/` HapticEngine)**:
  - Centralize haptic feedback behind semantic channels (using `HapticFeedbackConstants` / `VibrationEffect`, with cooldown/rate-limiting on rapid triggers):
    - `tap()`: subtle confirmation for navigation, drawer toggles, and secondary actions.
    - `snap()`: crisp alignment feedback for switches, filter pills, and threshold sliders.
    - `toggle()`: distinct state-change pulse for starting/pausing a backup or switching transport mode.
    - `success()`: rewarding double-pulse when a snapshot commits or FastCDC deduplication completes.
- **Choreographed Motion Primitives (`web/` & `android/`)**:
  - **Radial / Iris State Transitions**: Theme switches or primary connection-state changes (Idle <-> Syncing <-> Protected) should expand smoothly from the interaction origin rather than snapping abruptly.
  - **Squash-and-Rebound + Halo Pulse**: Primary action buttons and device status badges use spring physics (`damping ~0.6`, `response ~0.34s` or CSS spring cubic-bezier) with an expanding subtle halo ring on activation.
  - **Liquid Indicator Dots & Specular Sheen**: Live connection/sync indicators use a pop-in dot with an expanding ripple halo; key Bento cards may use subtle hover sheen or restrained 3D tilt (`±2°`) without visual clutter.
  - **Staggered Bento Reveal**: Dashboard cards, snapshot timelines, and diagnostic drawers reveal with a tight `25–30ms` per-item stagger.
- **Rewarding Backup Telemetry**:
  - Turn backup completion into a positive feedback moment by surfacing concrete, glanceable wins (e.g., chunks deduplicated, bandwidth saved, snapshot streak).
- **Interruptibility & Accessibility**:
  - All panel/drawer animations must be interruptible (generation-guarded or cancellable on rapid re-trigger) and never block background I/O.
  - Always respect `prefers-reduced-motion` (Web) and system animator scale settings (Android).

---
name: project-playbook
description: >-
  Engineering playbook for DroidShadow (server/ in Go, web/ in React+TypeScript,
  android/ in Kotlin+Jetpack Compose, macos/ in Swift+AppKit): build/test commands,
  8-locale i18n SSOT, Prism Dopamine UI & haptic standards, ADB packaging rules,
  and doc-sync procedures. Read before implementing features, editing UI strings,
  or preparing commits/releases.
---

# DroidShadow Engineering Playbook

## 1. Quick Build & Verification Commands

See `docs/VERIFICATION.md` for the full release gate matrix. Core daily commands:
- **Go server tests**: `cd server && go test ./...`
- **Go binary build**: `cd server && go build ./cmd/droidshadow`
- **Web UI typecheck & embedded build** (outputs to `server/internal/webui/dist/`): `cd web && npm run build`
- **Android debug/release APK**: `./scripts/build_android_apk.sh` (or `cd android && ./gradlew testDebugUnitTest`)
- **macOS `.app` bundle** (optional `--adb <path>`): `./scripts/build_macos_app.sh`
- **Zero-disk vault verify drill**: `droidshadow verify --repo <vault>`

## 2. Localization (SSOT — 8 Locales)

Never hardcode user-visible strings. Every new UI key must be added across all **8 locales** in the same change, with English (`en`) as fallback:
- **Web UI (`web/src/i18n/`)**: `en.json`, `zh-Hans.json`, `zh-HK.json`, `zh-TW.json`, `ja.json`, `ko.json`, `fr.json`, `es.json` via `t("key")`.
- **Android (`android/app/src/main/res/`)**: `values/strings.xml` (`en`), `values-zh-rCN/`, `values-zh-rHK/`, `values-zh-rTW/`, `values-ja/`, `values-ko/`, `values-fr/`, `values-es/`.
- Keep `README.md` (and localized `README.{zh-CN,ja,fr}.md` when user-facing features change) aligned.

## 3. Product Taste: Prism Dopamine UI & Tactile Standards

Both `web/` and `android/` follow "Quiet Luxury" Prism Dopamine craft:
- **Color Systems**: 10 curated palettes (5 Light: Prism Pearl, Bauhaus Gallery, Monet Waterlily, Kyoto Matcha, Terracotta Sun; 5 Dark: Prism Twilight, Nordic Fjord, Tokyo Cyber, Velvet Rose, Espresso Gold) using `in oklab` gradients, CSS `subgrid` card alignment, and `scrollbar-gutter: stable`.
- **Android Semantic Haptics (`HapticEngine`)**: Route all haptics through `tap()`, `snap()`, `toggle()`, and `success()` with rate-limiting.
- **Choreographed Motion**: Circular Iris `startViewTransition` theme switches, squash-and-rebound spring physics, liquid ripple status dots, and `25–30ms` staggered Bento reveals.
- **Interruptibility & Accessibility**: Animations must be interruptible, never block I/O, and strictly honor `prefers-reduced-motion` (Web) and system animator scale (Android).

## 4. Cross-Platform ADB Distribution & Detection

- Never depend on runtime downloads from `dl.google.com` (unreliable/blocked in mainland China).
- Prefer executable-relative `adb(.exe)` lookup (`<exeDir>/adb`, `bin/adb`, `platform-tools/adb`) before `PATH`.
- Bundle minimal official `adb` binaries in release artifacts (`--adb` flag / CI release workflow) and surface OS-aware install guidance + **Re-detect ADB** in the Web UI when missing.

## 5. Doc-Sync Procedure (Pre-Commit)

1. **Module / UI workspace / capability changed**: Update the relevant row or section in `docs/ARCHITECTURE.md` (keep strictly `< 150` lines; no bugfix prose or TODOs).
2. **Active focus, blockers, stage status, or next actions changed**: Update `docs/ROADMAP.md` in place (`< 100` lines).
3. **HTTP/mTLS endpoint, SSE event, CLI flag, or storage format changed**: Update `docs/PROTOCOL.md`.
4. **Trust zone, auth gate, privilege/sandbox scope, or failure mode changed**: Update `docs/SECURITY_BOUNDARIES.md`.
5. **Build/test/drill command changed**: Update `docs/VERIFICATION.md` and Section 1 above.
6. **Architectural trade-off made or reversed**: Update `key_decisions/<module>.md` in place (collapse superseded details) and refresh `key_decisions/INDEX.md`.
7. **Milestone or fix finished**: Record non-trivial rationale directly in the Structured Commit Body (`Why:`, optional `Trade-offs:`, `Verified:`); keep `dev_logs/YYYY-MM-DD_<topic>.md` strictly optional for historical or non-code investigations.

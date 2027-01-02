---
name: project-playbook
description: >-
  Engineering playbook for DroidShadow (server/ in Go, web/ in React+TypeScript,
  android/ in Kotlin+Jetpack Compose, macos/ in Swift+AppKit): unified
  build/test/verification gate matrix, Versioning SSOT policy, 8-locale i18n
  SSOT, Prism Dopamine UI & haptic standards, ADB packaging rules, and
  project-specific release steps. Read before implementing features, editing UI
  strings, or preparing commits/releases.
---

# DroidShadow Engineering Playbook

> Sole owner of build/test/verification commands, SemVer policy, locale lists, UI/platform craft pitfalls, and project-specific release steps. Generic SpecGate governance and Doc-Sync rules live in plugin `AGENTS.md`.

## 1. Build, Test & Verification Matrix

Run every applicable gate before proposing a commit or cutting a release:

| Gate | Exact Command / Procedure | Required Before |
| :--- | :--- | :--- |
| **Go Server Unit & Integration Tests** | `cd server && go test ./...` | Every commit touching `server/` |
| **Go Server Race Detector** | `cd server && go test -race ./internal/repo ./internal/api ./internal/adb ./internal/tlsauth ./internal/mcp ./internal/launcher` | Concurrency, SSE, transport, MCP, or vault changes |
| **Go Single-Binary Compile** | `cd server && go build ./cmd/droidshadow` | Every commit touching `server/` or `web/` |
| **Web UI Typecheck** | `cd web && npm run typecheck` | Every commit touching `web/` |
| **Web UI Embedded Bundle** (`server/internal/webui/dist/`) | `cd web && npm run build` | Every commit touching `web/` (before `go test`/`go build`) |
| **Android Companion Unit Tests** | `cd android && ./gradlew testDebugUnitTest` | Every commit touching `android/` |
| **Android Companion APK Build** | `./scripts/build_android_apk.sh` | Companion feature milestones & releases |
| **macOS Menu Bar `.app` Bundle** (optional `--adb <path>`) | `./scripts/build_macos_app.sh` | Changes to `macos/`, `AppIcon.iconset`, or release builds |
| **Web 8-Locale Key Parity** | `node -e 'const fs=require("fs"),p="web/src/i18n",en=Object.keys(JSON.parse(fs.readFileSync(p+"/en.json")));for(const f of fs.readdirSync(p).filter(x=>x.endsWith(".json")&&x!=="en.json")){const k=Object.keys(JSON.parse(fs.readFileSync(p+"/"+f)));const m=en.filter(x=>!k.includes(x)),e=k.filter(x=>!en.includes(x));if(m.length||e.length){console.error(f,{missing:m,extra:e});process.exit(1)}}console.log("All 8 web locales in parity:",en.length,"keys")'` | Any Web UI string change |
| **Android 8-Locale Key Parity** | Verify all 8 `android/app/src/main/res/values*/strings.xml` files match `values/strings.xml` keys | Any Android UI string change |
| **Cross-Language FastCDC / BLAKE3 Parity** | `cd server && go test ./internal/chunker` and `cd android && ./gradlew testDebugUnitTest` | Any chunker or hashing change |
| **Spec Hygiene, Line Budgets & Version SSOT** | `python3 ~/.gemini/config/plugins/specgate/scripts/pre_commit_lint.py --check .` | Every commit & spec/release edit |
| **Zero-Disk Vault Integrity Verify** | `droidshadow verify --repo <test-vault>` (or Web UI Settings -> **Vault Integrity Verify**) | Any change to `internal/repo`, `internal/crypto`, or `internal/chunker` |
| **Zero-Write Dry-Run & Sanitized Report Check** | Run **Dry-Run Snapshot** in Time Machine; confirm `DRILL_REPORT.md` has zero plaintext PII and clears on `vault/lock` | Any change to drill, structured viewers, or vault lifecycle |
| **Safe Sandbox Physical Device Rehearsal** | Restore test folder to `/sdcard/DroidShadow_TestRestore/<id>` (with `.nomedia`), verify files, then run **Cleanup Sandbox** | Any change to `adb.RestoreToDevice` or `cleanup-sandbox` |

## 2. Versioning SSOT (SemVer)

- **Policy**: `PATCH` (bugfixes, diagnostics, minor polish), `MINOR` (new user-facing features, endpoints, or milestones), `MAJOR` (breaking protocol, vault format, or CLI changes).
- **Version-Bearing Files**: Tracked mechanically in `.agents/specgate.json` (`versionFiles`) and checked by `pre_commit_lint.py --check .` — do not duplicate the file list here.

## 3. Localization (SSOT — 8 Locales)

Every new user-visible UI key must be added across all **8 locales** in the same change, with English (`en`) as fallback:
- **Web UI (`web/src/i18n/`)**: `en.json`, `zh-Hans.json`, `zh-HK.json`, `zh-TW.json`, `ja.json`, `ko.json`, `fr.json`, `es.json` via `t("key")`.
- **Android (`android/app/src/main/res/`)**: `values/strings.xml` (`en`), `values-zh-rCN/`, `values-zh-rHK/`, `values-zh-rTW/`, `values-ja/`, `values-ko/`, `values-fr/`, `values-es/`.
- **README Mirrors**: Keep `README.md`, `README.zh-CN.md`, `README.ja.md`, and `README.fr.md` aligned at PR merge / release.

## 4. Product Taste, Platform & Engineering Pitfalls

- **Prism Dopamine UI & Tactile Standards (`web/` & `android/`)**:
  - **10 Curated Color Systems**: 5 Light (`Prism Pearl`, `Bauhaus Gallery`, `Monet Waterlily`, `Kyoto Matcha`, `Terracotta Sun`) and 5 Dark (`Prism Twilight`, `Nordic Fjord`, `Tokyo Cyber`, `Velvet Rose`, `Espresso Gold`) using `in oklab` gradients, CSS `subgrid` card alignment, and `scrollbar-gutter: stable`.
  - **Android Semantic Haptics (`HapticEngine`)**: Route all haptics through `tap()`, `snap()`, `toggle()`, and `success()` with rate-limiting.
  - **Choreographed Motion**: Circular Iris `startViewTransition` theme switches, squash-and-rebound spring physics, liquid ripple status dots, and `25–30ms` staggered Bento reveals.
  - **Interruptibility & Accessibility**: Animations must be interruptible, never block I/O, and strictly honor `prefers-reduced-motion` (Web) and system animator scale (Android).
- **Cross-Platform ADB Distribution & Detection**:
  - Never depend on runtime downloads from `dl.google.com` (unreliable/blocked in mainland China).
  - Prefer executable-relative `adb(.exe)` lookup (`<exeDir>/adb`, `bin/adb`, `platform-tools/adb`) before `PATH`.
  - Bundle minimal official `adb` binaries in release artifacts (`--adb` flag / `.github/workflows/release.yml`) and surface OS-aware install guidance + **Re-detect ADB** in the Web UI when missing.

## 5. Project-Specific Release Steps

1. Bump SemVer consistently across `.agents/specgate.json` (`versionFiles`) and run `pre_commit_lint.py --check .` plus all applicable Section 1 gates (including `cd web && npm run build` before Go tests/builds so `server/internal/webui/dist/` is fresh).
2. Sync `README.md` and all localized mirrors (`README.zh-CN.md`, `README.ja.md`, `README.fr.md`) before PR merge or release tagging.
3. Build release artifacts (`./scripts/build_android_apk.sh`, `./scripts/build_macos_app.sh` with `--adb <path>` when bundling locally) or publish cross-platform archives via `.github/workflows/release.yml`.

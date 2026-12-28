# DroidShadow Active Roadmap

> Living cross-session handoff (`< 100` lines). Read at session start and overwrite in place as milestones progress; chronological history belongs in `dev_logs/`.

## 1. Current Focus
- **Active Stage**: Post-`v0.3.1` scoping — **Stage 2 (Optional Shizuku Extension)** & **Stage 3 (Windows / Linux System Tray Wrappers)**.
- **Primary Objective**: Extend wireless non-root coverage to `Android/data` and `Android/obb` via opt-in Shizuku without weakening stock non-root compatibility, and bring `macos/`-grade tray UX to Windows and Linux.

## 2. Open Decisions & Blockers
- [ ] **Shizuku File-Access Bridge**: Decide between Shizuku `UserService` streaming vs. Binder-proxied file descriptors for `Android/data` and `Android/obb` while preserving Kotlin FastCDC streaming (`4 MiB` bounded buffer) and graceful fallback when Shizuku is absent or stopped.
- [ ] **Windows & Linux Tray Implementation**: Choose CGo-free pure-Go tray / thin native host binaries matching `macos/DroidShadowMenuBar.swift` (`READY_URL=` handoff, live vault/ADB status, graceful `/api/v1/system/shutdown`, and executable-relative `adb(.exe)` bundling).

## 3. Stage Checklist & Exit Criteria
- [x] **Stage 0 — Core Encrypted Vault, ADB Transport & macOS Host (`v0.1.x`)**: FastCDC + BLAKE3 + Zstd + Argon2id/AES-256-GCM packs, zero-temp-disk USB ADB, embedded Web UI, and native macOS menu bar `.app`.
- [x] **Stage 1 — All-Wireless mTLS, Restore Drills & Prism Dopamine UI (`v0.2.0`)**: QR mTLS + mDNS discovery, pure-Kotlin FastCDC/BLAKE3, strict hardware-serial `device_id` binding, zero-disk verify + Safe Sandbox restore, 4-workspace Web UI, 10 palettes, and 8 locales across Web & Android.
- [x] **Stage 1.5 — Agent-Native MCP Server, JSON CLI, Wi-Fi ADB Diagnostics & Mobile UX Polish (`v0.3.0`–`v0.3.1`)**: Built-in pure-Go MCP server (loopback Streamable HTTP `POST /mcp` + stdio `droidshadow mcp`), `runtime.json` discovery + app-private `bin/droidshadow` symlink (auto-removed when disabled), sub-ms `Repo.SnapshotCount()` health check, compact backup/device summaries (incl. `paired_mtls`), `--json` daemon-attached CLI (`status`, `devices`, `snapshots`), loopback-only L0–L3 policy gate + unconditional SMS OTP redaction, Settings UI card across 8 locales, portable `integrations/agent-skill/SKILL.md`, structured Wi-Fi ADB connect diagnostics (`pairing_required`/`port_refused`/`network_unreachable`) + host `adbkey.pub` rotation awareness, and swipeable Android `HorizontalPager` tabs.
- [ ] **Stage 2 — Optional Shizuku Extension (`Android/data`, `Android/obb`)**: Opt-in Shizuku check/permission flow in Companion Settings; wireless snapshots read `Android/data` & `Android/obb` when authorized, cleanly fall back to ADB baseline inheritance when unavailable, and pass Android unit tests + 8-locale parity.
- [ ] **Stage 3 — Native Windows & Linux System Tray Wrappers**: Tray wrappers manage `droidshadow desktop --no-open`, enforce active-backup quit guards, bundle minimal official `adb` binaries (zero `dl.google.com` runtime downloads), and ship via `.github/workflows/release.yml`.

## 4. Next Immediate Actions
1. Author an ADR in `key_decisions/android_non_root_scope.md` locking down Shizuku trust boundaries, SELinux/OEM edge cases, and non-root fallback invariants before writing Companion code.
2. Prototype opt-in Shizuku detection and scoped `Android/data` + `Android/obb` streaming in `android/`, verifying byte-for-byte baseline compatibility with USB ADB snapshots.
3. Spec and prototype Windows (`systray` / Win32) and Linux (`AppIndicator` / SNI) tray hosts matching `macos/DroidShadowMenuBar.swift` lifecycle semantics.

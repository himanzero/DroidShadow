# DroidShadow System Architecture

> Living system map (`< 150` lines). Describes **what exists now** and **how modules connect**.
> See [SECURITY_BOUNDARIES.md](./SECURITY_BOUNDARIES.md) for trust/risk invariants, [PROTOCOL.md](./PROTOCOL.md) for wire/API contracts, [VERIFICATION.md](./VERIFICATION.md) for test/drill gates, [key_decisions/INDEX.md](../key_decisions/INDEX.md) for ADRs, and `dev_logs/` for chronological history.

## 1. Non-Negotiable Goals

1. **Non-Root Compatibility**: Works on stock Android 11–16+ (AOSP, ColorOS, HyperOS) without unlocking the bootloader or breaking OS sandboxes.
2. **True Incremental Encrypted Snapshots**: FastCDC (`512 KiB / 1 MiB / 4 MiB`) + BLAKE3 deduplication + conditional Zstd + AES-256-GCM inside immutable Time Machine snapshots.
3. **Open, Portable Personal Data**: Contacts, SMS, call logs, calendar events, app inventory, and homescreen layouts stored as encrypted JSON/media blobs inside the vault.
4. **Zero-Dependency Single Binary**: Pure-Go PC server (`droidshadow`) with the React + Vite Web UI embedded via `go:embed`, paired with a native Swift macOS menu bar host and Kotlin Android Companion.

## 2. System Boundary Diagram

```text
+-----------------------------------+    USB ADB (exec-out / reverse)    +----------------------------------------+
|    Android Device & Companion     | <================================> |         DroidShadow PC Server          |
|  (ADB + Kotlin/Compose App V3)    |  or Wi-Fi ADB / LAN mTLS (:8766)   |                 (Go)                   |
|                                   |                                    |                                        |
|  - /sdcard FastCDC + BLAKE3       |                                    |  - ADB Client (USB / Wi-Fi / mDNS)     |
|  - ContentResolver Backup/Restore |                                    |  - FastCDC + BLAKE3 + Zstd + AES-GCM   |
|  - QR mTLS Pairing + NsdManager   |                                    |  - 64 MiB "DSCK" Packs + NDJSON Index  |
|  - WorkManager Background Sync    |                                    |  - Local ECDSA CA & mTLS + mDNS        |
|  - 8-Locale Prism Dopamine UI     |                                    |  - HTTP/mTLS v1 API + SSE + Web UI     |
+-----------------------------------+                                    +-------------------+--------------------+
                                                                                             | manages lifecycle
                                                                         +-------------------v--------------------+
                                                                         |     Native macOS Menu Bar Host         |
                                                                         |     (Swift/AppKit, LSUIElement)        |
                                                                         +----------------------------------------+
```

## 3. Module Map (Single Responsibility)

| Module / Path | Owns ("What") | Must NOT Own (Boundary) | Key ADR |
| :--- | :--- | :--- | :--- |
| `server/internal/chunker` | Deterministic Gear-table FastCDC (`droidshadow-fastcdc-gear-v1`) | Encryption, network, disk layout | [storage_and_fastcdc.md](../key_decisions/storage_and_fastcdc.md) |
| `server/internal/crypto` | Argon2id master-key wrapping, AES-256-GCM with AAD binding | Passphrase persistence, HTTP auth | [storage_and_fastcdc.md](../key_decisions/storage_and_fastcdc.md) |
| `server/internal/repo` | 64 MiB `"DSCK"` packs, NDJSON index, snapshots, restore, zip, GC, zero-disk verify & dry-run drills | ADB transport, UI rendering | [storage_and_fastcdc.md](../key_decisions/storage_and_fastcdc.md), [restore_drill_and_verify.md](../key_decisions/restore_drill_and_verify.md) |
| `server/internal/adb` | USB framed `exec-out`, wireless `adb pull`, mDNS pair/connect, hardware serial identity, layered baselines, homescreen capture, `/sdcard` restore & Safe Sandbox cleanup | Vault cryptography, LAN mTLS | [transport_and_adb.md](../key_decisions/transport_and_adb.md), [restore_drill_and_verify.md](../key_decisions/restore_drill_and_verify.md) |
| `server/internal/tlsauth` & `internal/mdns` | Local ECDSA P-256 CA, dynamic LAN SAN certs, 5-min QR pairing, per-device mTLS certs/revocation, `_droidshadow._tcp.local.` discovery | Vault encryption keys, ADB transport | [transport_and_adb.md](../key_decisions/transport_and_adb.md) |
| `server/internal/api` & `internal/launcher` | HTTP/mTLS v1 API, SSE (`CloseSSE` on shutdown), vault lifecycle, single-instance desktop launcher & port fallback | Raw chunking/pack internals | [web_ui_and_i18n.md](../key_decisions/web_ui_and_i18n.md) |
| `web/` -> `server/internal/webui/dist` | React 19 + TS + Vite embedded SPA: 4 workspaces (Overview, Time Machine, Devices, Settings), 3-stage Connect Wizard, 10 Prism Dopamine palettes, 8 locales | Direct filesystem/ADB access | [web_ui_and_i18n.md](../key_decisions/web_ui_and_i18n.md) |
| `macos/` | Swift/AppKit menu bar agent (`DroidShadowMenuBar.swift`), bundled `AppIcon.icns`, optional bundled `adb`, graceful bidirectional shutdown | Backup/storage engine logic | [web_ui_and_i18n.md](../key_decisions/web_ui_and_i18n.md) |
| `android/` | Kotlin/Compose V3 Companion (`Backup`, `Restore`, `Settings`), pure-Kotlin FastCDC/BLAKE3, `ContentResolver` backup & idempotent restore, `DeviceIdentityStore`, QR mTLS, `WorkManager` sync, 8 locales | Root/OEM private DB bypasses | [android_non_root_scope.md](../key_decisions/android_non_root_scope.md), [transport_and_adb.md](../key_decisions/transport_and_adb.md) |

## 4. On-Disk & Runtime State

```text
<BackupRepoRoot>/
├── config.json / keys/    # Vault metadata, KDF salt/params, Argon2id-wrapped master key
├── index/chunks.idx       # Append-only NDJSON chunk & pack index
├── packs/ (or data/)      # Encrypted & conditionally Zstd-compressed 64 MiB "DSCK" packs
└── snapshots/             # Immutable encrypted snapshot manifests
```

- **Desktop Config (`os.UserConfigDir()/DroidShadow/app.json`)**: Recent vault paths only (**never** passphrases).
- **Server Runtime Data (`data/`, configurable via `DROIDSHADOW_DATA_DIR`, gitignored)**: `excludes.json`, `adb_prefs.json`, and local CA/mTLS state.
- **Android Companion State**: `SharedPreferences("droidshadow_identity", MODE_PRIVATE)` (`allowBackup="false"`), cached mTLS cert/fingerprint (`MTLSStore`), plus `excludes.json` & `adb_prefs.json` synced via `updated_at` last-write-wins.
- **Temp Footprint**: Zero temp disk on USB ADB; single-file transient temp dir (`concurrency=1`, cleaned on close) on Wireless ADB `adb pull`.

## 5. Open Roadmap

- [ ] **Optional Shizuku Extension**: Privileged non-root access to `Android/data` and `Android/obb` via Shizuku.
- [ ] **Cross-Platform Tray Wrappers**: Native Windows and Linux system tray wrappers matching `macos/`.

# DriodShadow System Architecture

## 1. Design Goals

1. **Non-Root Compatibility**: Works out of the box on modern Android devices (Android 11–16+, including ColorOS, HyperOS, and AOSP) without unlocking the bootloader or breaking system integrity.
2. **True Incremental Snapshots**: After the initial baseline, subsequent backups skip unchanged files by `(size, mtime_ns)` and deduplicate modified files at sub-file block boundaries via FastCDC, producing immutable Time Machine-style snapshots.
3. **Open, Portable Formats**: Structured personal datasets (installed app inventory, device profile, contacts, SMS, call logs, calendar events) are stored as encrypted JSON streams inside the vault, searchable in the Web UI and restorable across device brands.
4. **Zero-Dependency Single Binary**: The PC server compiles to a single pure-Go binary (`driodshadow`) with the React + TypeScript + Vite Web UI embedded via `go:embed`.

---

## 2. High-Level Architecture

```text
+-----------------------------------+      USB ADB (exec-out / reverse)      +-----------------------------------------+
|     Android Device & Companion    | <====================================> |          DriodShadow PC Server          |
|   (ADB + Kotlin Companion V1)     |     or Wi-Fi ADB (mDNS / LAN HTTP)     |                 (Go)                    |
|                                   |                                        |                                         |
|  - USB / Wi-Fi ADB /sdcard pull   |                                        |  - ADB Client (devices/mdns/pair/pull)  |
|  - ContentResolver Extractor:     |                                        |  - FastCDC + BLAKE3 + Zstd + AES-256-GCM|
|    Contacts, SMS, Calls, Calendar |                                        |  - 64 MiB "DSCK" Packs + NDJSON Index   |
|  - PackageManager App Inventory   |                                        |  - HTTP v1 API + Embedded React Web UI  |
|  - [Planned] Shizuku / WorkManager|                                        |  - macOS Swift/AppKit Menu Bar Host     |
+-----------------------------------+                                        +-----------------------------------------+
```

---

## 3. Core Modules & Current Status

### 3.1 Go Server (`server/`) — `[Implemented]`

- **Content-Addressed Storage Engine (`internal/chunker`, `internal/crypto`, `internal/repo`)**:
  - **Chunking**: Deterministic Gear-table **FastCDC** (Min `512 KiB`, Avg `1 MiB`, Max `4 MiB`) with **BLAKE3** content hashing.
  - **Compression & Encryption**: Conditional **Zstd** compression followed by **AES-256-GCM** authenticated encryption with AAD binding. The master key is wrapped with **Argon2id** derived from the user's passphrase (never persisted to disk).
  - **Pack Layout**: Appends encrypted chunks into self-describing 64 MiB `"DSCK"` pack files indexed via an append-only NDJSON index.
  - **Snapshots, Restore & GC**: Writes immutable encrypted snapshot manifests (`Snapshot`), supports full traversal-safe restoration (`repo.RestoreSnapshot` / `driodshadow restore`), snapshot deletion/pruning (`DeleteSnapshot` / `PruneSnapshots`), and mark-and-sweep pack compaction (`repo.GC` / `driodshadow gc`) with atomic NDJSON index rewriting.
- **USB & Wireless ADB Transport (`internal/adb`)**:
  - **Zero-Temp-Disk Pull**: Scans `/sdcard/.` (symlink-safe Toybox `find -exec stat`) and streams changed files directly via `adb exec-out cat` into the FastCDC/crypto pipeline.
  - **Stable Hardware-Serial Baseline**: Resolves `ro.serialno` / `ro.boot.serialno` (with mDNS serial fallback) as the snapshot `DeviceID`, ensuring incremental baselines remain intact when switching between USB and Wi-Fi ADB or across dynamic wireless ports.
  - **Device & App Metadata**: Captures hardware properties (including ColorOS `ro.vendor.oplus.market.name`) and installed package metadata without storing redundant APK binaries.
  - **Wireless Debugging & Companion Provisioning**: Built-in `adb mdns services` discovery, `adb pair`, `adb connect`, `adb disconnect`, one-click companion APK install + `adb reverse` tunnel provisioning, and `ACTION_SYNC_NOW` companion sync triggering with strict host/port and flag-injection validation.
- **HTTP v1 API & Desktop Launcher (`internal/api`, `internal/launcher`, `cmd/driodshadow`)**:
  - Zero-argument desktop launch with single-instance detection, port fallback (`+1..+20`), auto-browser opening, dynamic vault lifecycle (`/api/v1/vault/{init,unlock,lock,recent}`), Server-Sent Events (`GET /api/v1/events`), and opt-in graceful shutdown (`POST /api/v1/system/shutdown`).

### 3.2 Embedded Web UI (`web/`) — `[Implemented]`

- Built with **React 19 + TypeScript 5 + Vite 6**, embedded into `server/internal/webui/dist` via `go:embed`.
- **Prism Dopamine Design System**: **Prism Pearl** (light) and **Prism Twilight** (dark) themes with Circular Iris `startViewTransition` switching, staggered Bento cards, and 8-locale internationalization (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`) with browser-language auto-detection defaulting to English (`en`).
- **Core Views**:
  - **Vault Gate & Stage**: Create/unlock vaults, manage/remove Recent Vaults shortcuts without deleting disk files, live SSE-driven USB/Wi-Fi ADB status & backup progress, one-click Companion App install & personal-data sync trigger, clickable scan warnings modal, and interactive **Developer Mode / USB Debugging & Wi-Fi ADB Pairing Modal** (with mDNS auto-discovery).
  - **Time Machine & File Explorer**: Snapshot ribbon, directory tree browsing, search/type filters, and `<dialog>` inline decrypted preview (images, video, audio, PDF, text).
  - **Apps & Device / Personal Datasets Viewer**: Searchable views for `installed_apps`, `device_info`, `contacts` (with full contact card modal and `.vcf` vCard 3.0 / UTF-8 `.csv` export), `sms`, `call_logs`, and `calendar`.

### 3.3 Native macOS Menu Bar Host (`macos/`) — `[Implemented]`

- Pure Swift / AppKit (`LSUIElement=true`) menu bar agent (`DriodShadowMenuBar.swift`) bundled with the 10-size Option A1 `AppIcon.icns` via `scripts/build_macos_app.sh`.
- Manages the `driodshadow-bin desktop --no-open` lifecycle, surfaces live vault/USB status, provides Finder/log shortcuts, and enforces active-backup quit confirmation.

### 3.4 Android Companion App (`android/`) — `[Implemented: V1]`

- Kotlin + Jetpack Compose app (`com.driodshadow.companion`, Prism Dopamine UI, semantic `HapticEngine`, `en` / `zh-rCN` strings).
- Extracts **Contacts**, **SMS Messages**, **Call Logs**, **Calendar Events**, and **Device Profile** via `ContentResolver` after explicit runtime permission grants, uploading them over HTTP v1 (`/api/v1/sessions/*`) via USB (`adb reverse`) or LAN Wi-Fi.

---

## 4. Vault Directory Layout (On Disk)

```text
<BackupRepoRoot>/
├── config.json            # Vault metadata (repo ID, KDF salt/params, wrapped master key, FastCDC config)
├── index/                 # Append-only NDJSON chunk & pack index
├── packs/                 # Encrypted & compressed 64 MiB "DSCK" pack files
└── snapshots/             # Immutable encrypted snapshot manifests
```

Desktop UI preferences (last & recent vault paths — **never** passphrases) are stored in `os.UserConfigDir()/DriodShadow/app.json`.

---

## 5. Development Progress & Pending TODOs

### Completed Milestones

- [x] Core FastCDC + BLAKE3 + Zstd + Argon2id/AES-256-GCM pack repository & CLI (`init`, `backup-dir`, `snapshots`, `restore`)
- [x] Zero-temp-disk USB ADB streaming backup, ColorOS market name detection, and installed apps inventory (`devices`, `backup-adb`, `export-structured`)
- [x] Embedded Prism Dopamine Web UI with bilingual i18n, snapshot timeline, inline decrypted preview, and Vault Gate
- [x] Native macOS Menu Bar `.app` host, Option A1 `AppIcon.icns`, and bidirectional graceful quit
- [x] Interactive Developer Mode & USB Debugging setup guide modal and clickable scan warnings modal
- [x] V1 Android Companion App (`android/`) for Contacts, SMS, Call Logs, and Calendar + Web UI viewers
- [x] Built-in Web UI Wi-Fi ADB mDNS discovery, pairing (`adb pair`), and connection (`adb connect`)

### Pending Backlog / TODOs

- [ ] **Web UI Batch & Full-Snapshot Restore**: Expose `repo.RestoreSnapshot` and selective folder download / `adb push` restore flows in the Web UI.
- [ ] **Android Companion Background Sync & mTLS**: Add `WorkManager` periodic sync (Wi-Fi SSID + charging constraints), QR-code mDNS server discovery, and mutual TLS (mTLS) certificate pinning.
- [ ] **Optional Shizuku Extension**: Support privileged non-root access to `Android/data` and `Android/obb` via Shizuku.
- [ ] **Cross-Platform Tray Wrappers**: Native system tray wrappers for Windows and Linux (matching the macOS Menu Bar experience).
- [x] **Vault Garbage Collection / Pruning**: Snapshot deletion/retention pruning (`keep_last`), mark-and-sweep unreferenced chunk removal, and pack compaction inside `internal/repo`, HTTP API, CLI `gc`, and Web UI Diagnostics.

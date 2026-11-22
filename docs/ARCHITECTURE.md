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
|   (ADB + Kotlin Companion V2)     |   or Wi-Fi ADB / LAN mTLS (:8766)    |                 (Go)                    |
|                                   |                                        |                                         |
|  - USB / Wi-Fi ADB /sdcard pull   |                                        |  - ADB Client (devices/mdns/pair/pull)  |
|  - ContentResolver Extractor:     |                                        |  - FastCDC + BLAKE3 + Zstd + AES-256-GCM|
|    Contacts, SMS, Calls, Calendar |                                        |  - 64 MiB "DSCK" Packs + NDJSON Index   |
|  - WorkManager Background Sync    |                                        |  - Local CA & mTLS Pairing (`tlsauth`)  |
|  - QR mTLS Client Cert Pinning    |                                        |  - HTTP/mTLS v1 API + Embedded Web UI   |
|  - [Planned] Shizuku Extension    |                                        |  - macOS Swift/AppKit Menu Bar Host     |
+-----------------------------------+                                        +-----------------------------------------+
```

---

## 3. Core Modules & Current Status

### 3.1 Go Server (`server/`) — `[Implemented]`

- **Content-Addressed Storage Engine (`internal/chunker`, `internal/crypto`, `internal/repo`)**:
  - **Chunking**: Deterministic Gear-table **FastCDC** (Min `512 KiB`, Avg `1 MiB`, Max `4 MiB`) with **BLAKE3** content hashing.
  - **Compression & Encryption**: Conditional **Zstd** compression followed by **AES-256-GCM** authenticated encryption with AAD binding. The master key is wrapped with **Argon2id** derived from the user's passphrase (never persisted to disk).
  - **Pack Layout**: Appends encrypted chunks into self-describing 64 MiB `"DSCK"` pack files indexed via an append-only NDJSON index.
  - **Snapshots, Restore & GC**: Writes immutable encrypted snapshot manifests (`Snapshot`), supports full, selective, and streaming `.zip` restoration (`repo.RestoreSnapshot`, `repo.RestoreWithOptions`, `repo.WriteZipArchive`, `driodshadow restore`) with size pre-filtered BLAKE3 content-hash deduplication across both `"skip"` and `"overwrite"` conflict policies, path-traversal protection, snapshot deletion/pruning (`DeleteSnapshot` / `PruneSnapshots`), and mark-and-sweep pack compaction (`repo.GC` / `driodshadow gc`) with atomic NDJSON index rewriting.
- **USB & Wireless ADB Transport (`internal/adb`)**:
  - **Zero-Temp-Disk Pull**: Scans `/sdcard/.` (symlink-safe Toybox `find -exec stat`) and streams changed files directly via `adb exec-out cat` into the FastCDC/crypto pipeline.
  - **ADB Push Restoration (`adb.RestoreToDevice`)**: Restores full snapshots or selected directories/files back onto a connected Android device inside `/sdcard` or `/storage/emulated/0`, with directory creation caching, existing-file size pre-filtering + streaming BLAKE3 hash deduplication (`HashRemoteFile`), best-effort `mtime` preservation (`os.Chtimes` + `TZ=UTC0 touch -m -t`), temp-file cleanup, and context cancellation.
  - **Stable Hardware-Serial Baseline**: Resolves `ro.serialno` / `ro.boot.serialno` (with mDNS serial fallback) as the snapshot `DeviceID`, ensuring incremental baselines remain intact when switching between USB and Wi-Fi ADB or across dynamic wireless ports.
  - **Device & App Metadata**: Captures hardware properties (including ColorOS `ro.vendor.oplus.market.name`) and installed package metadata without storing redundant APK binaries.
  - **Wireless Debugging & Companion Provisioning**: Built-in `adb mdns services` discovery, `adb pair`, `adb connect`, `adb disconnect`, one-click companion APK install + `adb reverse` tunnel provisioning, and `ACTION_SYNC_NOW` companion sync triggering with strict host/port and flag-injection validation.
- **HTTP/mTLS v1 API & Desktop Launcher (`internal/api`, `internal/tlsauth`, `internal/launcher`, `cmd/driodshadow`)**:
  - Zero-argument desktop launch with single-instance detection, port fallback (`+1..+20`), auto-browser opening, dynamic vault lifecycle (`/api/v1/vault/{init,unlock,lock,recent,gc}`), Server-Sent Events (`GET /api/v1/events`), and opt-in graceful shutdown (`POST /api/v1/system/shutdown`).
  - **Zero-Trust LAN mTLS (`internal/tlsauth`)**: Automatically initializes a persistent ECDSA P-256 local CA + SAN-aware LAN server certificate (`--tls-addr`, default `0.0.0.0:8766`), issues 5-minute single-use QR pairing sessions (`/api/v1/pair/{start,exchange}`), signs per-device X.509 client certificates, and supports immediate device revocation (`DELETE /api/v1/pair/devices/{id}`).

### 3.2 Embedded Web UI (`web/`) — `[Implemented]`

- Built with **React 19 + TypeScript 5 + Vite 6**, embedded into `server/internal/webui/dist` via `go:embed`.
- **Prism Dopamine Design System**: **Prism Pearl** (light) and **Prism Twilight** (dark) themes with Circular Iris `startViewTransition` switching, staggered Bento cards, and 8-locale internationalization (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`) with browser-language auto-detection defaulting to English (`en`).
- **Core Views**:
  - **Vault Gate & Stage**: Create/unlock vaults, manage/remove Recent Vaults shortcuts without deleting disk files, live SSE-driven USB/Wi-Fi ADB status & backup progress, a dedicated **All-Wireless Backup (`mTLS`)** stage zone (`VaultStage`) surfacing paired wireless device count, device names, pairing/management entry independent of ADB, and live `wireless_sync` SSE progress (device, phase, files/chunks/bytes bar + auto-clearing commit status), one-click Companion App install & personal-data sync trigger, clickable scan warnings modal, and interactive **Developer Mode / USB Debugging, Wi-Fi ADB & mTLS QR Pairing Modal** (with mDNS discovery, QR code rendering, and paired device revocation).
  - **Time Machine & File Explorer (`FileExplorer.tsx`, `RestoreModal.tsx`)**: Snapshot ribbon, directory tree browsing, search/type filters, `<dialog>` inline decrypted preview (images, video, audio, PDF, text), multi-select folder/file checkboxes, streaming `.zip` archive download, and an async Restore Modal supporting selective or full-snapshot recovery to a local PC folder or attached phone (`adb push` into `/sdcard` with `skip`/`overwrite` conflict policies and live SSE progress).
  - **Personal Data, App Inventory & Device Info Views (`StructuredViewer.tsx`)**: Three dedicated top-level workspace tabs separating **Personal Data** (`contacts` with detail modal, single-contact restore, and `.vcf`/`.csv` export, `sms`, `call_logs`, `calendar`, plus multi-select record checkboxes and confirmation-gated Companion restore triggering), **App Inventory** (`installed_apps`), and **Device Info** (`device_info`).

### 3.3 Native macOS Menu Bar Host (`macos/`) — `[Implemented]`

- Pure Swift / AppKit (`LSUIElement=true`) menu bar agent (`DriodShadowMenuBar.swift`) bundled with the 10-size Option A1 `AppIcon.icns` via `scripts/build_macos_app.sh`.
- Manages the `driodshadow-bin desktop --no-open` lifecycle, surfaces live vault/USB status, provides Finder/log shortcuts, and enforces active-backup quit confirmation.

### 3.4 Android Companion App (`android/`) — `[Implemented: V3]`

- Kotlin + Jetpack Compose app (`com.driodshadow.companion`, Prism Dopamine UI, semantic `HapticEngine`, `en` / `zh-rCN` strings).
- **Bidirectional Personal Data Sync & Idempotent Restore (`ContentExtractor`, `ContentRestorer`)**:
  - **Backup**: Extracts **Contacts** (including title, nickname, addresses, websites, events, and notes), **SMS Messages**, **Call Logs**, **Calendar Events**, and **Device Profile** via `ContentResolver` after explicit runtime permission grants, uploading them over USB (`adb reverse`) or LAN mTLS (`/api/v1/sessions/*`).
  - **Restore**: Fetches decrypted vault snapshots (`GET /api/v1/snapshots`, `GET /api/v1/snapshots/{id}/structured/{kind}`) manually or via `ACTION_RESTORE_PERSONAL` intent and idempotently writes non-duplicate entries back into Android `ContactsContract`, `CallLog.Calls`, `CalendarContract`, and `Telephony.Sms` (`DefaultSmsHelper` + `RoleManager.ROLE_SMS` temporary Default SMS role flow + post-restore Default Apps reminder).
- **QR mTLS Pairing (`MTLSStore`, ZXing)**: Scans `driodshadow://pair?...` QR codes (or opens deep links), pins the PC CA's SHA-256 fingerprint, generates an on-device ECDSA P-256 keypair, exchanges for a signed X.509 client certificate, and authenticates seamlessly over HTTPS without manual Bearer tokens.
- **All-Wireless File Incremental Backup (`Blake3`, `FastCdcChunker`, `FileBackupScanner`, `FileBackupUploader`, `FileBackupCard`)**: Pure-Kotlin dependency-free BLAKE3-256 and streaming FastCDC (`512 KiB / 1 MiB / 4 MiB`, `driodshadow-fastcdc-gear-v1`, bounded single reusable 4 MiB buffer) matching Go `server/internal/chunker/fastcdc.go` byte-for-byte. Scans user-selected `/sdcard` directories (`DCIM`, `Pictures`, `Documents`, `Download`) after All Files Access (`MANAGE_EXTERNAL_STORAGE` on Android 11+ / `READ_EXTERNAL_STORAGE` on Android ≤10), diffs manifests against `last_snapshot_id = "latest"`, batch-checks `/api/v1/chunks/exists`, uploads only missing chunks via `PUT /api/v1/chunks/{hash}`, and registers files in batches.
- **Background Periodic Sync (`WorkManager`)**: Configurable `PeriodicWorkRequest` (`6h` / `12h` / `24h`, unmetered Wi-Fi + optional charging constraint) via `BackgroundSyncWorker` and `SyncScheduler`, running both personal data and incremental file backup under a `FOREGROUND_SERVICE_TYPE_DATA_SYNC` foreground notification with throttled progress updates.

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

- [x] **Web UI Batch & Full-Snapshot Restore**: Expose selective/full snapshot extraction (`repo.RestoreWithOptions`), streaming `.zip` download (`repo.WriteZipArchive`), and `/sdcard`-confined `adb push` restoration (`adb.RestoreToDevice`) in the Web UI with SSE progress.
- [x] **Companion Personal Data Restoration (V3)**: Bidirectional, deduplicated restore of **Contacts**, **SMS** (with guided temporary Default SMS App role via `RoleManager`), **Call Logs**, and **Calendar Events** via Android Companion (`ContentRestorer`) and Web UI `POST /api/v1/adb/restore-companion`.
- [x] **Android Companion Background Sync & mTLS**: `WorkManager` periodic sync (unmetered Wi-Fi + optional charging constraints), offline ZXing QR pairing (`driodshadow://pair?...`), CA SHA-256 fingerprint pinning, and X.509 mutual TLS (mTLS) client certificate issuance/revocation.
- [x] **All-Wireless File Incremental Backup (mTLS)**: Port deterministic FastCDC (`driodshadow-fastcdc-gear-v1`) + BLAKE3 chunking and `/sdcard` file scanning to the Android Companion (`POST /api/v1/sessions/{id}/manifest`, `POST /api/v1/chunks/exists`, `PUT /api/v1/chunks/{hash}`, `POST /api/v1/sessions/{id}/files`) with `FileBackupCard` UI, `dataSync` foreground notifications, and live PC Server `wireless_sync` SSE progress in the Web UI for cable-free photo/file deduplicated backup interoperable with USB ADB baselines.
- [ ] **Optional Shizuku Extension**: Support privileged non-root access to `Android/data` and `Android/obb` via Shizuku.
- [ ] **Cross-Platform Tray Wrappers**: Native system tray wrappers for Windows and Linux (matching the macOS Menu Bar experience).
- [x] **Vault Garbage Collection / Pruning**: Snapshot deletion/retention pruning (`keep_last`), mark-and-sweep unreferenced chunk removal, and pack compaction inside `internal/repo`, HTTP API, CLI `gc`, and Web UI Diagnostics.

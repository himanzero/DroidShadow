# DroidShadow System Architecture

## 1. Design Goals

1. **Non-Root Compatibility**: Works out of the box on modern Android devices (Android 11–16+, including ColorOS, HyperOS, and AOSP) without unlocking the bootloader or breaking system integrity.
2. **True Incremental Snapshots**: After the initial baseline, subsequent backups skip unchanged files by `(size, mtime_ns)` and deduplicate modified files at sub-file block boundaries via FastCDC, producing immutable Time Machine-style snapshots.
3. **Open, Portable Formats**: Structured personal datasets (installed app inventory, device profile, contacts, SMS, call logs, calendar events) are stored as encrypted JSON streams inside the vault, searchable in the Web UI and restorable across device brands.
4. **Zero-Dependency Single Binary**: The PC server compiles to a single pure-Go binary (`droidshadow`) with the React + TypeScript + Vite Web UI embedded via `go:embed`.

---

## 2. High-Level Architecture

```text
+-----------------------------------+      USB ADB (exec-out / reverse)      +-----------------------------------------+
|     Android Device & Companion    | <====================================> |          DroidShadow PC Server          |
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
  - **Snapshots, Restore & GC**: Writes immutable encrypted snapshot manifests (`Snapshot`), supports full, selective, and streaming `.zip` restoration (`repo.RestoreSnapshot`, `repo.RestoreWithOptions`, `repo.WriteZipArchive`, `droidshadow restore`) with size pre-filtered BLAKE3 content-hash deduplication across both `"skip"` and `"overwrite"` conflict policies, path-traversal protection, snapshot deletion/pruning (`DeleteSnapshot` / `PruneSnapshots`), and mark-and-sweep pack compaction (`repo.GC` / `droidshadow gc`) with atomic NDJSON index rewriting.
- **USB & Wireless ADB Transport (`internal/adb`)**:
  - **Zero-Temp-Disk Framed Pull & Device-Side Prune**: `ScanRemoteFiles` compiles exclude rules via `buildFindPruneClauses` into device-side `find ... \( ... \) -prune -o -type f -print0 | xargs -0 -n 100 stat` (retaining Go-side `matchesAnyExclude` as defense-in-depth). `OpenRemoteFile` / `OpenRemoteFileWithTimeout` wraps `adb exec-out` in a POSIX `sh` framing check (`__DS_OK__\n` on readable open, `__DS_ERR__:<err>\n` draining up to 512 bytes on non-fatal per-file open failure before any chunk writes, and `io.ErrUnexpectedEOF` on abrupt disconnect) behind an `idleTimeoutReader` watchdog (default `30s` wireless, `60s` USB, overridable via `BackupOptions.IdleTimeout`).
  - **ADB Push Restoration (`adb.RestoreToDevice`)**: Restores full snapshots or selected directories/files back onto a connected Android device inside `/sdcard` or `/storage/emulated/0`, with directory creation caching, existing-file size pre-filtering + streaming BLAKE3 hash deduplication (`HashRemoteFile`), best-effort `mtime` preservation (`os.Chtimes` + `TZ=UTC0 touch -m -t`), temp-file cleanup, and context cancellation.
  - **Strict Hardware-Serial Identity & Layered Baseline**: Resolves `ro.serialno` / `ro.boot.serialno` (with mDNS serial or non-wireless USB serial fallback via `ResolveHardwareSerial` / `ResolveDeviceIdentity`) as the snapshot `DeviceID`, retrying `GetDeviceInfo` up to 2 times on ephemeral `host:port` wireless serials and failing cleanly if unavailable (preventing orphaned full backups under `IP:port`). `resolveBaseline` uses strict exact ID matching (`DeviceID`, `AltDeviceIDs`, `transportSerial`, `extractMDNSSerial`) with **no model-based fuzzy fallback** so two same-model phones never cross-contaminate baselines, while layering the newest complete `adb` snapshot beneath a newer `protocol-v1` complete snapshot (plus newer `incomplete` snapshots oldest-to-newest) for hardware-bound devices so `Android/data` and `Android/obb` entries are preserved across wireless/ADB alternation.
  - **Device & App Metadata**: Captures hardware properties (including ColorOS `ro.vendor.oplus.market.name`) and installed package metadata without storing redundant APK binaries, plus optional unlocked ADB homescreen layout screenshots (`CaptureHomescreen` with minus-one detection, status-bar cropping for page-change hashing, and no page-count limit) stored in `Snapshot.HomescreenPages` and served via `GET /api/v1/snapshots/{id}/homescreen/{index}`.
  - **Wireless Debugging, Identity Sync & Companion Provisioning**: Built-in `adb mdns services` discovery, `adb pair`, `adb connect`, `adb disconnect`, `GET /api/v1/adb/device-identity` (loopback/mTLS-restricted hardware serial & model lookup deduplicated across USB and Wi-Fi transports, returning `200`/`404`/`409`), one-click companion APK install (returning `hardware_device_id` and `device_model` when resolvable) + `adb reverse` tunnel provisioning, and `ACTION_SYNC_NOW` / `ACTION_RESTORE_PERSONAL` companion launches passing validated `--es hardware_device_id` and `--es hardware_device_model` Intent extras with strict host/port and flag-injection validation.
- **HTTP/mTLS v1 API & Desktop Launcher (`internal/api`, `internal/tlsauth`, `internal/launcher`, `cmd/droidshadow`)**:
  - Zero-argument desktop launch with single-instance detection, port fallback (`+1..+20`), auto-browser opening, dynamic vault lifecycle (`/api/v1/vault/{init,unlock,lock,recent,gc}`), Server-Sent Events (`GET /api/v1/events`), HTTP `ReadTimeout: 120s`, and opt-in graceful shutdown (`POST /api/v1/system/shutdown`) that calls `Server.CloseSSE()` before `httpSrv.Shutdown` / `tlsSrv.Shutdown` so active SSE streams never stall exit.
  - **Connection Resilience, Transport Concurrency & Watchdogs**: `BackupDevice` defaults wireless ADB concurrency to `1` (`4` for USB) and retries fatal disconnect/timeout errors (`MaxRetries`: `3` wireless / `1` USB, exponential backoff from `RetryBaseDelay=2s`) after probing and reconnecting via `Connect` (`host:port`) or `DiscoverMDNS` (mDNS) before falling back to an `incomplete: true` partial snapshot. `resolveAutoBackupSerial` probes wireless candidates in parallel and prefers mDNS TLS-connect (`_adb-tls-connect._tcp`) over static `host:port` for the same hardware serial. Background watchers poll ADB every `8s` with cached `wifiInfo` + lightweight `ProbeDevice`, hiding unresponsive zombie Wi-Fi endpoints after `4` failed probes (`~32s`), evicting expired sessions, and marking stalled wireless syncs `"interrupted"`.
  - **Zero-Trust LAN mTLS (`internal/tlsauth`)**: Automatically initializes a persistent ECDSA P-256 local CA + SAN-aware LAN server certificate (`--tls-addr`, default `0.0.0.0:8766`), issues 5-minute single-use QR pairing sessions (`/api/v1/pair/{start,exchange}`), signs per-device X.509 client certificates, and supports immediate device revocation (`DELETE /api/v1/pair/devices/{id}`).

### 3.2 Embedded Web UI (`web/`) — `[Implemented]`

- Built with **React 19 + TypeScript 5 + Vite 6**, embedded into `server/internal/webui/dist` via `go:embed`.
- **Prism Dopamine Design System**: **Prism Pearl** (light) and **Prism Twilight** (dark) themes with Circular Iris `startViewTransition` switching, staggered Bento cards, and 8-locale internationalization (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`) with browser-language auto-detection defaulting to English (`en`).
- **Core Views**:
  - **Vault Gate & Stage**: Create/unlock vaults, manage/remove Recent Vaults shortcuts without deleting disk files, live SSE-driven USB-prioritized / Wi-Fi ADB status & transport-aware backup progress, an OS-aware **ADB Environment Guide** (`ADBEnvGuide` in `VaultStage` and `DiagnosticsPanel`, displaying `host_os`/`host_arch`, resolved `adb_path`, platform-specific install commands with one-click copy when `adb` is missing, and a **Re-detect ADB** button), a dedicated **All-Wireless Backup (`mTLS`)** stage zone (`VaultStage`) surfacing paired wireless device count, device names, pairing/management entry independent of ADB, and live `wireless_sync` SSE progress (including amber `"interrupted"` resume banners), one-click Companion APK install, **Editable Glob Excludes Modal** (`ExcludesModal` with pre-filled defaults, syntax guide, regex misinput warning, server-authoritative sync with `stage.excludesSyncFailed` error surfacing and out-of-order push guarding), **Two-Level App-Grouped Warnings Modal** (`WarningsModal` summarizing restricted `Android/data|obb|media` apps with `installed_apps` labels and drill-down to raw logs), and interactive **Developer Mode / USB Debugging, Wi-Fi ADB & mTLS QR Pairing Modal**.
  - **Time Machine & File Explorer (`SnapshotTimeline.tsx`, `FileExplorer.tsx`, `RestoreModal.tsx`)**: Snapshot ribbon (distinguishing `incomplete` interrupted snapshots with amber warning styling and `Backup Interrupted` badges, and surfacing a subtle per-card device row with `device_model`, a compact middle-ellipsized monospace `device_id` pill when distinct, and full `device_model · device_id` tooltips for unmistakable multi-device vaults), directory tree browsing, search/type filters, ascending/descending column sorting (name, size, modified time descending by default, chunks), `<dialog>` inline decrypted preview (images, video, audio, PDF, text), multi-select folder/file checkboxes, streaming `.zip` archive download, and an async Restore Modal supporting selective or full-snapshot recovery to a local PC folder or attached phone (`adb push` into `/sdcard` with `skip`/`overwrite` conflict policies and live SSE progress).
  - **Personal Data, App Inventory & Device Info Views (`StructuredViewer.tsx`, `HomescreenGallery.tsx`)**: Three dedicated top-level workspace tabs separating **Personal Data** (`contacts` with detail modal, single-contact restore, and `.vcf`/`.csv` export, `sms` with a non-root sandbox scope notice explaining standard SMS vs. OS-isolated 5G Messages/RCS and OEM-protected OTP codes, `call_logs`, `calendar`, plus multi-select record checkboxes and confirmation-gated Companion restore triggering), **App Inventory** (`installed_apps`, paired with a collapsible **Homescreen Layout** screenshot gallery and latest-snapshot fallback), and **Device Info** (`device_info`).

### 3.3 Native macOS Menu Bar Host (`macos/`) — `[Implemented]`

- Pure Swift / AppKit (`LSUIElement=true`) menu bar agent (`DroidShadowMenuBar.swift`) with a custom vector template status bar icon (matching the tilted phone + shield + orbital ring app icon silhouette, plus dual-arrow orbital sync state) and bundled 10-size Option A1 `AppIcon.icns` via `scripts/build_macos_app.sh` (which also supports `--adb <path>` to bundle `adb` into `Contents/MacOS/adb`, matching `adb.NewClient` executable-relative lookup).
- Manages the `droidshadow-bin desktop --no-open` lifecycle, surfaces live vault/USB status, provides Finder/log shortcuts, and enforces active-backup quit confirmation.

### 3.4 Android Companion App (`android/`) — `[Implemented: V3]`

- Kotlin + Jetpack Compose app (`com.droidshadow.companion`, Prism Dopamine UI, semantic `HapticEngine`, 8 locales matching Web UI with in-app instant language switcher) organized into a **3-Tab (`TabRow`) architecture**: **Backup** (Mode 1 App Direct Wireless mTLS + Mode 2 Remote PC ADB Backup trigger, each with transparent sandbox/capability notices), **Restore**, and **Settings** (numbered section headers `01`–`06`: Language, Device Identity, mTLS pairing, auto-prefilled server connection, File Backup + Glob excludes editor, Background Sync).
- **PC-Verified Hardware Device Identity (`DeviceIdentityStore`)**: Dedicated `SharedPreferences("droidshadow_identity", MODE_PRIVATE)` store (`android:allowBackup="false"`) enforcing strict two-tier `resolveEffectiveDeviceId(manufacturer, model)` across all pairing, manual sync, background sync, and remote PC ADB trigger flows with **no legacy `MTLSStore.deviceId` fallback**: uses the user-confirmed PC-verified `hardware_device_id` when bound, or a per-install `"${slug(manufacturer)}-${slug(model)}-${fallbackSuffix}"` (6-char lowercase hex via `SecureRandom`) when unbound. Receives hardware identity candidates from PC ADB Intent extras (`hardware_device_id`, `hardware_device_model`) or manual Settings sync (`GET /api/v1/adb/device-identity`), presenting an interactive confirmation dialog on initial bind, silently ignoring exact matches, and warning with Replace / Keep Current choices on ID mismatch; Settings `DeviceIdentityCard` displays Bound (emerald) vs. Temporary ID (amber) status and a **Sync Hardware ID from PC** action.
- **Bidirectional Personal Data Sync & Idempotent Restore (`ContentExtractor`, `ContentRestorer`)**:
  - **Backup**: Extracts **Contacts** (including title, nickname, addresses, websites, events, and notes), **SMS Messages** (standard Android `Telephony.Sms.CONTENT_URI` with an inline UI sandbox notice clarifying that carrier 5G Messages/RCS and OEM-protected OTP codes are isolated by Android/OEM sandboxes), **Call Logs**, **Calendar Events**, and **Device Profile** via `ContentResolver` after explicit runtime permission grants, uploading them over USB (`adb reverse`, `--ez structured_only true` when triggered by PC ADB) or LAN mTLS (`/api/v1/sessions/*`).
  - **Restore**: Fetches decrypted vault snapshots (`GET /api/v1/snapshots`, `GET /api/v1/snapshots/{id}/structured/{kind}`) manually or via `ACTION_RESTORE_PERSONAL` intent and idempotently writes non-duplicate entries back into Android `ContactsContract`, `CallLog.Calls`, `CalendarContract`, and `Telephony.Sms` (`DefaultSmsHelper` + `RoleManager.ROLE_SMS` temporary Default SMS role flow + post-restore Default Apps reminder).
- **QR mTLS Pairing & Cached TLS Config (`MTLSStore`, ZXing)**: Scans `droidshadow://pair?...` QR codes (or opens deep links), pins the PC CA's SHA-256 fingerprint, generates an on-device ECDSA P-256 keypair, exchanges for a signed X.509 client certificate, caches the constructed `MTLSConfig` (`SSLSocketFactory` + `HostnameVerifier`) under `configLock` (invalidated on pairing/unpairing), and authenticates seamlessly over HTTPS without manual Bearer tokens. Remote `adb reverse` sync/restore intents use ephemeral in-memory base URL/token overrides without overwriting saved LAN settings.
- **All-Wireless Full-Storage Incremental Backup & Unified Excludes (`Blake3`, `FastCdcChunker`, `FileBackupScanner`, `FileBackupUploader`, `ExcludesStore`, `ExcludesSyncReceiver`)**: Pure-Kotlin dependency-free BLAKE3-256 and streaming FastCDC (`512 KiB / 1 MiB / 4 MiB`, `droidshadow-fastcdc-gear-v1`, bounded single reusable 4 MiB buffer) matching Go `server/internal/chunker/fastcdc.go` byte-for-byte. Scans full `/sdcard` storage via `scanAll` after All Files Access (`MANAGE_EXTERNAL_STORAGE` on Android 11+ / `READ_EXTERNAL_STORAGE` on Android ≤10) using unified Glob/path exclude rules persisted on both the phone (`Android/data/com.droidshadow.companion/files/excludes.json`) and the PC server (`data/excludes.json`, gitignored, configurable via `DROIDSHADOW_DATA_DIR`), and synchronized over HTTP/mTLS (`GET`/`PUT /api/v1/adb/excludes`) as well as ADB timestamp sync (`updated_at`) across Web UI edits, Companion exclude edits, and APK/PC-triggered backups. Wireless snapshots automatically inherit prior baseline `Android/data/` and `Android/obb/` entries on the server.
- **Remote PC ADB Backup Trigger & Resilient Polling**: Calls `POST /api/v1/adb/backup` (passing `device_id` and authoritative `excludes`) and polls `/api/v1/adb/backup/status` every `2s` with up to `10` consecutive error retries (`2s`..`5s` backoff, localized `pc_adb_reconnecting` status), `ON_RESUME` status/excludes recovery in `MainActivity`, and `FLAG_KEEP_SCREEN_ON` while backups run so OEM power managers do not kill Wi-Fi ADB mid-transfer.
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

Desktop UI preferences (last & recent vault paths — **never** passphrases) are stored in `os.UserConfigDir()/DroidShadow/app.json`.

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
- [x] **Android Companion Background Sync & mTLS**: `WorkManager` periodic sync (unmetered Wi-Fi + optional charging constraints), offline ZXing QR pairing (`droidshadow://pair?...`), CA SHA-256 fingerprint pinning, and X.509 mutual TLS (mTLS) client certificate issuance/revocation.
- [x] **All-Wireless File Incremental Backup (mTLS)**: Port deterministic FastCDC (`droidshadow-fastcdc-gear-v1`) + BLAKE3 chunking and `/sdcard` file scanning to the Android Companion (`POST /api/v1/sessions/{id}/manifest`, `POST /api/v1/chunks/exists`, `PUT /api/v1/chunks/{hash}`, `POST /api/v1/sessions/{id}/files`) with `FileBackupCard` UI, `dataSync` foreground notifications, and live PC Server `wireless_sync` SSE progress in the Web UI for cable-free photo/file deduplicated backup interoperable with USB ADB baselines.
- [ ] **Optional Shizuku Extension**: Support privileged non-root access to `Android/data` and `Android/obb` via Shizuku.
- [ ] **Cross-Platform Tray Wrappers**: Native system tray wrappers for Windows and Linux (matching the macOS Menu Bar experience).
- [x] **Vault Garbage Collection / Pruning**: Snapshot deletion/retention pruning (`keep_last`), mark-and-sweep unreferenced chunk removal, and pack compaction inside `internal/repo`, HTTP API, CLI `gc`, and Web UI Diagnostics.

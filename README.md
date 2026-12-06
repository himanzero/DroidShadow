# DroidShadow

[![Release](https://img.shields.io/github/v/release/himanzero/DroidShadow)](https://github.com/himanzero/DroidShadow/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/himanzero/DroidShadow/total)](https://github.com/himanzero/DroidShadow/releases)
[![Stars](https://img.shields.io/github/stars/himanzero/DroidShadow?style=flat)](https://github.com/himanzero/DroidShadow/stargazers)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Linux%20%7C%20Windows%20%7C%20Android-blue.svg)](#prerequisites-macos--linux--windows)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8.svg)](https://go.dev/)
[![Kotlin](https://img.shields.io/badge/Kotlin-2.3%2B-7F52FF.svg)](https://kotlinlang.org/)
[![React](https://img.shields.io/badge/React-19-61DAFB.svg)](https://react.dev/)
[![Android](https://img.shields.io/badge/Android-Non--Root%20Companion-3DDC84.svg)](#android-companion-app-contacts-sms-call-logs--calendar)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

![DroidShadow Social Preview](docs/assets/social-preview.png)

**DroidShadow** is an open-source, **non-root** encrypted full & incremental backup system for Android devices. It backs up your phone efficiently to a personal computer (**macOS / Linux / Windows**) or LAN host with content-defined deduplication, immutable snapshot timelines, and an embedded local Web UI.

## Current Capabilities

- **Non-Root USB & Wireless ADB Incremental Backup**:
  - Zero-temp-disk streaming pull of `/sdcard` over USB (and resilient `adb pull` sync transfers with automatic reconnect + live retry countdown over Wireless ADB), automatically skipping unchanged files on incremental runs.
  - **Installed App Inventory** (package name, version code, installer metadata — without redundantly storing APK binaries) and **Device Hardware & OS Profile** (including OPPO / ColorOS marketing name detection).
  - Android 11+ **Wireless Debugging (Wi-Fi ADB)** is built directly into the Web UI (**Wi-Fi ADB** button / Connection Guide modal) with LAN mDNS auto-discovery, 6-digit pairing (`adb pair`), and one-click connect (`adb connect`).
- **FastCDC Content-Defined Chunking & Encrypted Vault**:
  - **FastCDC + BLAKE3** content-addressed deduplication, conditional **Zstd** compression, and **Argon2id + AES-256-GCM** encryption inside self-describing 64 MiB pack files (your passphrase derives the master key in memory and is never written to disk).
  - Immutable snapshots with timeline browsing (including per-card device identity badges and tooltips for multi-device vaults), decrypted inline browser preview (images, video, audio, PDF, text), direct file download, streaming `.zip` folder/batch export, selective or full-snapshot restoration (to a local PC folder or directly back onto a phone via `adb push` into `/sdcard` with skip/overwrite policies and a **Safe Sandbox** `/sdcard/DroidShadow_TestRestore/` mode with `.nomedia` isolation and one-click cleanup), **Zero-Footprint Restore Dry-Run & Vault Integrity Verify** (strictly in-memory AES-GCM + Zstd + BLAKE3 verification, streaming personal data `.md` readability checks with bounded on-demand previews, read-only target conflict/free-space diffing, and sanitized `DRILL_REPORT.md` export), snapshot deletion/retention pruning (`gc`), and CLI `restore` / `verify`.
- **Non-Root Android Companion App (`android/`)**:
  - Lightweight Kotlin + Jetpack Compose app that exports and restores **Contacts** (including title, nickname, addresses, websites, events, and notes), **SMS Messages** (standard Android `content://sms`; carrier 5G Messages/RCS and some OEM-protected OTP texts remain isolated in OS/OEM sandboxes), **Call Logs**, and **Calendar Events** after explicit runtime permission grants, syncing with the encrypted PC vault over USB (`adb reverse`) or zero-trust LAN **mTLS** (8 languages matching the Web UI, Prism Dopamine UI, semantic haptics).
  - **Idempotent Personal Data Restore**: Trigger directly from the Web UI's **Personal Data** tab or inside the Android app to pull any vault snapshot and restore non-duplicate contacts, call logs, calendar events, and SMS (with guided temporary Default SMS App switching via `RoleManager`).
  - **All-Wireless Incremental File & Personal Data Backup (`mTLS`)**: Pure-Kotlin streaming FastCDC + BLAKE3 chunking matches the Go server byte-for-byte, scanning full `/sdcard` shared storage via unified Glob exclude rules synced bidirectionally with the Web UI (`excludes.json`), with `WorkManager` periodic sync (`6h` / `12h` / `24h`, unmetered Wi-Fi + optional charging constraint) and `dataSync` foreground progress notifications. Server commits automatically preserve baseline `Android/data` & `Android/obb` entries across wireless snapshots.
  - **3-Tab Mobile UI, Hardware Device Identity Sync & Remote PC ADB Trigger**: Organized into **Backup**, **Restore**, and **Settings** tabs with transparent sandbox capability notices (`installed_apps`, `Android/data`, `Android/obb`, ROM-restricted `Android/media/<pkg>`, and 5G Message/RCS & OEM-protected OTP SMS limits), PC-verified hardware `device_id` binding (via ADB Intent or Settings **Device Identity** card with confirmation dialog so wireless and PC ADB snapshots unify cleanly while keeping same-model phones isolated), pre-filled mTLS connection settings, and an option to remotely trigger a full PC-side ADB backup from the phone (with a two-way PC-synced **Capture homescreen layout** checkbox directly below the trigger button) when USB or Wireless Debugging is active.
  - **QR mTLS Pairing**: Scan the Web UI's `mTLS QR` code to pin the PC's CA SHA-256 fingerprint and issue an X.509 client certificate for zero-trust Wi-Fi sync without USB or Developer Options.
  - Decrypted personal datasets, installed apps, and device hardware specs are organized into dedicated **Personal Data**, **App Inventory**, and **Device Info** tabs in the Web UI, with full contact card inspection and `.vcf` (vCard 3.0) / `.csv` export for direct Android/iOS import.
- **Prism Dopamine Embedded Web UI & Desktop Experience**:
  - Single-binary Go server embedding a **React + TypeScript + Vite** Web UI (zero runtime dependencies) with **Prism Pearl** (light) / **Prism Twilight** (dark) themes, 8-language support (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`) with browser-language auto-detection defaulting to English, real-time SSE device/backup streaming, a dedicated **All-Wireless Backup (`mTLS`)** status zone on the main stage with live wireless sync progress (device, phase, files/chunks/bytes bar + completion status), one-click Companion APK installation & personal-data sync, Recent Vaults management, and an interactive **Developer Mode, USB Debugging, Wi-Fi ADB & mTLS QR Pairing Modal**.
  - **Zero-Argument Desktop Launch**: Run the binary with no flags to initialize/unlock a vault in the browser, bind a local port automatically, and open your default browser. Includes an in-UI **Quit** button for clean shutdown across all platforms.
  - **Native macOS Menu Bar Host**: Packageable as `DroidShadow.app` (lives in the macOS menu bar without occupying the Dock) with live vault/USB status, one-click Web UI launch, Finder/log shortcuts, and graceful quit.

### Web UI Preview

| Prism Twilight (Dark) | Prism Pearl (Light) |
| :---: | :---: |
| ![Web UI Prism Twilight](docs/assets/webui-twilight.png) | ![Web UI Prism Pearl](docs/assets/webui-pearl.png) |

### Planned Roadmap

- Optional Shizuku integration (`Android/data`, `Android/obb`) and native Windows / Linux system tray wrappers

## Repository Structure

```text
DroidShadow/
├── android/               # V1 Android Companion App (Kotlin + Jetpack Compose)
├── data/                  # Local server runtime state (gitignored, e.g. excludes.json, adb_prefs.json; override via DROIDSHADOW_DATA_DIR)
├── docs/
│   ├── ARCHITECTURE.md    # System architecture, storage engine, and incremental sync design
│   └── PROTOCOL.md        # HTTP v1 device-to-PC synchronization protocol specification
├── key_decisions/         # Architecture Decision Records (ADRs)
├── dev_logs/              # Milestone development and verification logs
├── macos/                 # Native macOS menu bar host (Swift / AppKit) and AppIcon assets
├── scripts/               # Packaging scripts (build_macos_app.sh)
├── server/                # Go server (FastCDC repo, ADB transport, HTTP API, embedded Web UI)
└── web/                   # React 19 + TypeScript + Vite Web UI
```

---

## Prerequisites (macOS / Linux / Windows)

> **Prebuilt Releases**: GitHub Release archives bundle the minimal official `adb` binary alongside DroidShadow (looked up relative to the executable before falling back to `PATH`). If `adb` is missing when running from source, the Web UI automatically detects your OS and shows platform-specific install commands with a **Re-detect ADB** button.

Before building from source and connecting a phone:

1. **Go Toolchain**: Go 1.27+ (pure Go build, zero CGo required; only needed when building from source).
2. **ADB (Android Platform Tools)** available on your `PATH`:
   - **macOS**: `brew install android-platform-tools`
   - **Linux (Debian / Ubuntu)**: `sudo apt update && sudo apt install adb` (or extract official Android Platform Tools and add to `PATH`)
   - **Windows (PowerShell)**: `winget install Google.PlatformTools` (or extract Android Platform Tools and add its folder to `Path`)
3. **Enable Debugging on Your Phone** (after launching DroidShadow, you can also click the Shield emblem button or USB status pill in the Web UI to open the interactive setup guide):
   - Enable Developer Options: `Settings → About device / About phone → Version`, tap **Build number** (or **Version number**) 7 times.
   - Enable USB Debugging: `Settings → System & updates / Developer options`, turn on **USB debugging** (on OPPO / ColorOS devices, enabling **Disable permission monitoring** near the bottom is also recommended).
   - Connect a data-capable USB cable, check **Always allow from this computer** on the RSA prompt, and tap **Allow**.

---

## Quick Start by Platform

The easiest way to run DroidShadow is a **zero-argument launch** — it automatically binds a local port, opens your default browser, and lets you create (default `~/DroidShadowVault`, or an external SSD path) or unlock your encrypted vault in the browser.

### macOS

**Option A: Native Menu Bar `.app` (Recommended)**

Requires Xcode Command Line Tools (`swiftc`) and Go:

```bash
./scripts/build_macos_app.sh [--adb /path/to/adb]
open build/DroidShadow.app
```

Launching `DroidShadow.app` places a DroidShadow icon in the macOS **menu bar** (no Dock icon), starts the local server, and opens the Web UI. Click the menu bar icon anytime to inspect vault/USB status, open the Web UI, reveal the vault folder in Finder, view logs, or quit safely.

**Option B: Single Binary via Terminal**

```bash
cd server
go build -o ./bin/droidshadow ./cmd/droidshadow
./bin/droidshadow
```

### Linux

```bash
cd server
go build -o ./bin/droidshadow ./cmd/droidshadow
./bin/droidshadow
```

DroidShadow automatically opens your default browser via `xdg-open`. When finished, click **Quit** in the top-right corner of the Web UI to lock the vault and stop the server cleanly.

> **Linux USB Permissions Note**: If `adb devices` shows `no permissions`, ensure your user belongs to the `plugdev` group and appropriate Android `udev` rules are installed (or restart the adb daemon with proper permissions).

### Windows (PowerShell)

```powershell
cd server
go build -o .\bin\droidshadow.exe .\cmd\droidshadow
.\bin\droidshadow.exe
```

DroidShadow opens your default browser automatically. Click **Quit** in the Web UI (or press `Ctrl+C` in PowerShell) to safely close the vault and exit.

### Connecting Over Wi-Fi Debugging (Wireless ADB)

DroidShadow already supports backing up devices connected over LAN via Android 11+ Wireless Debugging:

1. On your phone, go to `Developer options → Wireless debugging` and tap **Pair device with pairing code**.
2. In the DroidShadow Web UI, click **Wi-Fi ADB** (or open the Connection Guide → **Wi-Fi Pair** tab): click a discovered LAN mDNS endpoint or enter the `IP:Port` + 6-digit code to pair and connect (or run `adb pair` / `adb connect` from Terminal).
3. Once connected, DroidShadow's Web UI and menu bar detect the wireless device automatically.

### Desktop Config Location

Recent vault paths are saved (without ever storing your passphrase) in your OS user config directory:
- **macOS**: `~/Library/Application Support/DroidShadow/app.json`
- **Linux**: `~/.config/DroidShadow/app.json`
- **Windows**: `%AppData%\DroidShadow\app.json`

---

## CLI Usage (Scripts / Cron / Headless)

**macOS / Linux (bash / zsh):**

```bash
cd server
go build -o ./bin/droidshadow ./cmd/droidshadow

# 1. List connected ADB devices
./bin/droidshadow devices

# 2. Initialize an encrypted vault
export DROIDSHADOW_PASSWORD="your-strong-passphrase"
./bin/droidshadow init --repo ~/Backups/FindX6Pro.shadowrepo

# 3. Run initial full or subsequent incremental USB/Wi-Fi ADB backup
./bin/droidshadow backup-adb --repo ~/Backups/FindX6Pro.shadowrepo

# 4. Back up any local PC directory into the same encrypted vault
./bin/droidshadow backup-dir --repo ~/Backups/FindX6Pro.shadowrepo --src ~/Documents/Notes

# 5. List snapshots and deduplication stats
./bin/droidshadow snapshots --repo ~/Backups/FindX6Pro.shadowrepo

# 6. Export installed app inventory or device info as JSON
./bin/droidshadow export-structured --repo ~/Backups/FindX6Pro.shadowrepo --kind installed_apps

# 7. Explicitly start the Web UI & HTTP server (--repo and passphrase are optional)
./bin/droidshadow serve --repo ~/Backups/FindX6Pro.shadowrepo --addr 127.0.0.1:8765

# 8. Restore the latest snapshot to a target directory
./bin/droidshadow restore --repo ~/Backups/FindX6Pro.shadowrepo --snapshot latest --dest ~/RestoredPhone

# 9. Verify vault or snapshot integrity in memory (zero disk writes)
./bin/droidshadow verify --repo ~/Backups/FindX6Pro.shadowrepo
./bin/droidshadow verify --repo ~/Backups/FindX6Pro.shadowrepo --snapshot latest --json

# 10. Prune older snapshots and compact unreferenced pack chunks
./bin/droidshadow gc --repo ~/Backups/FindX6Pro.shadowrepo --keep-last 5
```

**Windows (PowerShell):**

```powershell
$env:DROIDSHADOW_PASSWORD = "your-strong-passphrase"
.\bin\droidshadow.exe devices
.\bin\droidshadow.exe init --repo "$HOME\Backups\FindX6Pro.shadowrepo"
.\bin\droidshadow.exe backup-adb --repo "$HOME\Backups\FindX6Pro.shadowrepo"
.\bin\droidshadow.exe restore --repo "$HOME\Backups\FindX6Pro.shadowrepo" --snapshot latest --dest "$HOME\RestoredPhone"
```

---

## Android Companion App (Contacts, SMS, Call Logs & Calendar)

Because non-root `adb shell` cannot read system-protected Contacts, SMS, Call Logs, or Calendar databases, DroidShadow includes a lightweight **Kotlin Companion App** (`android/`) that reads them via `ContentResolver` after you grant permissions on the phone:

![DroidShadow Android Companion App](docs/assets/android-companion.png)

Release archives on GitHub Releases bundle the prebuilt Companion APK (alongside `adb`) so the Web UI **Install Phone App** button works out of the box. When running directly from source without building `android/`, the Web UI lets you upload a downloaded `.apk` file to install onto your phone via ADB, or you can build from source:

```bash
# Option A: Build using the helper script (requires JDK 17+ and Android SDK Platform 36)
./scripts/build_android_apk.sh --debug             # Build debug APK
./scripts/build_android_apk.sh --debug --install   # Build and install via adb

# Option B: Build manually with Gradle
#   On Windows PowerShell, use: .\gradlew.bat assembleDebug
cd android
./gradlew assembleDebug

# Install manually onto your connected phone and forward port 8765 over USB
adb install -r app/build/outputs/apk/debug/DroidShadow-v*-debug.apk
adb reverse tcp:8765 tcp:8765
```

### Building a Signed Release APK Locally

1. Generate a signing keystore once (stored **outside** the repository at `~/keys/droidshadow-release.jks` by default — back it up safely):

```bash
./scripts/build_android_apk.sh --init-keystore
```

2. Build a signed release APK (prompts securely for your keystore password if omitted):

```bash
./scripts/build_android_apk.sh --release

# Or pass custom keystore/alias or Gradle environment variables directly:
export DROIDSHADOW_KEYSTORE_PATH="$HOME/keys/droidshadow-release.jks"
export DROIDSHADOW_KEYSTORE_PASSWORD="your-keystore-password"
export DROIDSHADOW_KEY_ALIAS="droidshadow"
export DROIDSHADOW_KEY_PASSWORD="your-key-password"
cd android && ./gradlew assembleRelease
```

The signed APK is written to `android/app/build/outputs/apk/release/DroidShadow-v*-release.apk`.

> **CI Release Signing Note**: GitHub Actions (`.github/workflows/release.yml`) automatically builds a signed release APK when `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, and `ANDROID_KEY_PASSWORD` repository secrets are configured, and falls back to `assembleDebug` otherwise.

Open **DroidShadow** on your phone, tap **Grant Permissions**, **Test Connection**, and **Sync Selected to Vault** (unlock the vault on your PC first).

---

## Web UI Development Mode

To edit `web/` with live hot-reload:

```bash
cd web
npm install
npm run dev      # Dev server (proxies /api to 127.0.0.1:8765)
npm run build    # Builds production assets into server/internal/webui/dist/
```

After running `npm run build`, rebuild `server/` to embed the updated Web UI into the Go binary.

## Documentation

- [Architecture & Storage Design](docs/ARCHITECTURE.md)
- [HTTP v1 Sync Protocol Specification](docs/PROTOCOL.md)

## License

This project is licensed under the [MIT License](LICENSE).

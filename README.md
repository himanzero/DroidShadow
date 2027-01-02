# DroidShadow

<p align="center">
  <strong>English</strong> ·
  <a href="README.zh-CN.md">简体中文</a> ·
  <a href="README.ja.md">日本語</a> ·
  <a href="README.fr.md">Français</a>
</p>

[![Release](https://img.shields.io/github/v/release/himanzero/DroidShadow)](https://github.com/himanzero/DroidShadow/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/himanzero/DroidShadow/total)](https://github.com/himanzero/DroidShadow/releases)
[![Stars](https://img.shields.io/github/stars/himanzero/DroidShadow?style=flat)](https://github.com/himanzero/DroidShadow/stargazers)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Linux%20%7C%20Windows%20%7C%20Android-blue.svg)](#whats-inside-the-release-package)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

![DroidShadow Social Preview](docs/assets/social-preview.png)

**DroidShadow** is a free, open-source, **no-root** encrypted backup tool for Android phones. Think of it as a private local "Time Machine" on your own computer (**macOS / Linux / Windows**) or external SSD:

- **No cloud, no root required**: Your photos, files, contacts, SMS, call logs, and calendar stay encrypted in a local vault that only your passphrase can unlock.
- **Fast incremental backups**: Duplicate files and unchanged chunks are stored only once, saving disk space and making repeat backups quick.
- **Easy browser & mobile UI**: Manage snapshots, preview photos/videos/PDFs, export contacts (`.vcf` / `.csv`), and restore files right from your browser—or schedule automatic wireless backups from the Android app.

---

## What's Inside the Release Package?

Download the archive for your computer from [**GitHub Releases**](https://github.com/himanzero/DroidShadow/releases/latest). Every release package is **ready to run out of the box**—official `adb` and the Android Companion APK are already bundled inside, so you do **not** need to install developer tools or copy APKs manually.

| Platform | Download File | What's Inside | What You Actually Open |
| :--- | :--- | :--- | :--- |
| **macOS** | `DroidShadow-v*-macos-*.zip` | `DroidShadow.app` (contains the server, Web UI, bundled `adb`, and Companion APK), `ADB_NOTICE.txt` | **Double-click `DroidShadow.app`** (lives in your top menu bar and opens the Web UI in your browser). |
| **Windows** | `DroidShadow-v*-windows-amd64.zip` | `droidshadow.exe`, `adb.exe`, `AdbWinApi.dll`, `AdbWinUsbApi.dll`, `DroidShadow-*.apk`, `ADB_NOTICE.txt` | **Double-click `droidshadow.exe`**. Keep `adb.exe` and `.dll` files in the same folder; the app uses them automatically. |
| **Linux** | `DroidShadow-v*-linux-amd64.tar.gz` | `droidshadow`, `adb`, `DroidShadow-*.apk`, `ADB_NOTICE.txt` | **Run `./droidshadow`** in terminal or file manager. Keep `adb` in the same folder. |
| **Android (Standalone)** | `DroidShadow-v*.apk` | Android Companion App installer | Only needed if you want to install/update the phone app directly without connecting to the PC first. |

> **Tip**: You do **not** need to manually transfer `DroidShadow-*.apk` to your phone. Once the PC Web UI is running and your phone is connected, click **Install Phone App** in the Web UI to push it automatically.

---

## Quick Start (3 Steps)

1. **Launch DroidShadow on your computer**
   - Unzip the release archive and open `DroidShadow.app` (macOS), `droidshadow.exe` (Windows), or `./droidshadow` (Linux).
   - Your default browser will open automatically. (On macOS, you can also click the DroidShadow icon in the menu bar anytime to open the UI, reveal your vault in Finder, or quit safely.)
2. **Create or unlock your Vault**
   - Pick a folder to store your backups (default: `~/DroidShadowVault`, or an external SSD) and set a strong passphrase.
   - Your passphrase is never saved to disk—only you can decrypt your backups.
3. **Connect your phone**
   - **Option 1 (USB Cable)**: Enable *USB debugging* on your phone (click the Shield icon or USB status pill in the Web UI for a step-by-step guide) and plug in your cable.
   - **Option 2 (Wi-Fi ADB)**: Enable *Wireless debugging* on Android 11+, click **Wi-Fi ADB** in the Web UI, and pair with the 6-digit code.
   - **Option 3 (Zero-USB Wireless via Companion App)**: Install the Android app and scan the **mTLS QR** code in the Web UI—no USB cable or Developer Options needed for daily backups.

---

## How Should I Use It? (PC-Only vs. Phone App)

### 1. Using the PC App Alone (Without Installing the Phone App)

You can use DroidShadow **without installing anything on your phone**. Simply connect via USB or Wi-Fi ADB and click backup on your computer:

- **What it backs up**:
  - **Shared storage (`/sdcard`)**: Photos, videos, downloads, documents, music, and files exported by apps.
  - **Installed App Inventory**: A searchable list of your installed apps (package name, version, installer) without wasting space storing APK files.
  - **Device Info & Optional Homescreen Layout**: Phone model/OS profile and (if enabled) your homescreen layout.
- **What you can also do on PC**:
  - Browse snapshot timelines, preview photos/videos/audio/PDFs/text directly in the browser, download individual files or streaming `.zip` archives.
  - Restore files back to your phone (including a **Safe Sandbox** mode that restores into `/sdcard/DroidShadow_TestRestore/` so nothing existing is overwritten).
  - Verify backup integrity in memory without writing temporary files.
- **Limitation of PC-only mode**: Because Android blocks non-root `adb` from reading private system databases, **PC-only mode cannot back up Contacts, SMS, Call Logs, or Calendar**.

### 2. Installing the Android Companion App: 3 Backup Modes Compared

Once you install the **DroidShadow** app on your phone (via **Install Phone App** in the Web UI or the `.apk` file), you unlock personal data backup and wireless automation. Here is the exact difference between the three ways to start a backup:

| Feature / Difference | PC-Initiated Backup<br>*(Click Backup on PC)* | Phone-Initiated **Wireless Backup (`mTLS`)**<br>*(Tap Backup on Phone)* | Phone-Initiated **Trigger PC ADB Backup**<br>*(Tap Remote Trigger on Phone)* |
| :--- | :--- | :--- | :--- |
| **How it works** | Your PC pulls data over USB ADB (100% wired) or Wi-Fi ADB—and when LAN `mTLS` is paired, **Smart Hybrid Wireless Sync** automatically streams `/sdcard` & personal data over fast LAN `mTLS` first, then uses scoped Wi-Fi ADB only for `Android/data`, `obb`, apps & homescreen in one atomic snapshot. | Your phone scans files and uploads encrypted chunks directly to your PC over Wi-Fi. | Your phone acts as a remote control, telling your PC to run a full (or Smart Hybrid) ADB backup. |
| **Needs USB or Developer Options?** | Yes (USB Debugging or Wi-Fi ADB). | **No** (just scan **mTLS QR** once to pair). | Yes (PC and phone must already be connected via USB or Wi-Fi ADB). |
| **Shared Storage (`/sdcard`)** | ✅ Yes | ✅ Yes (synced exclude rules) | ✅ Yes |
| **Contacts, SMS, Call Logs, Calendar** | ⚠️ Sync from Phone App or Web UI **Personal Data** tab | ✅ **Yes (included automatically)** | ⚠️ Sync from Phone App or Web UI **Personal Data** tab |
| **`Android/data` & `Android/obb` / App Inventory** | ✅ Yes *(within OS limits)* | ❌ Restricted by Android sandbox *(server keeps your last ADB baseline)* | ✅ Yes *(within OS limits)* |
| **Homescreen Layout** | ✅ Optional | ❌ Not supported | ✅ Optional *(checkbox right below the button)* |
| **Scheduled Background Backup** | ❌ Manual (or CLI cron) | ✅ **Yes** (`6h` / `12h` / `24h`, Wi-Fi + optional charging) | ❌ One-shot manual trigger |
| **Best for** | First full backup, large video transfers over USB, capturing app inventory. | **Hands-free daily backups** (photos + contacts/SMS/calls while charging on Wi-Fi). | Sitting on the couch with your PC awake and Wi-Fi ADB connected, triggering a full ADB backup from your phone. |

![DroidShadow Android Companion App](docs/assets/android-companion.png)

### 3. Restoring Your Data

- **Files & Folders**: Restore to a folder on your PC, download as `.zip`, or push directly back to your phone's `/sdcard` (choose Skip, Overwrite, or **Safe Sandbox** `/sdcard/DroidShadow_TestRestore/` with one-click cleanup).
- **Contacts, SMS, Call Logs & Calendar**: Restore directly from the **Restore** tab in the Android app (or trigger from the Web UI **Personal Data** tab) with automatic duplicate detection—or export Contacts as `.vcf` (vCard 3.0) / `.csv` to import into any Android or iPhone.

---

## Web UI Preview

8 built-in languages (`English`, `简体中文`, `繁體中文 (香港 / 台灣)`, `日本語`, `한국어`, `Français`, `Español`) with **10 curated artistic light & dark color palettes** (**Prism Pearl**, **Bauhaus Gallery**, **Monet Waterlily**, **Kyoto Matcha**, **Terracotta Sun**, **Prism Twilight**, **Nordic Fjord**, **Tokyo Cyber**, **Velvet Rose**, **Espresso Gold**):

| Prism Twilight (Dark) | Prism Pearl (Light) |
| :---: | :---: |
| ![Web UI Prism Twilight](docs/assets/webui-twilight.png) | ![Web UI Prism Pearl](docs/assets/webui-pearl.png) |

---

## Good to Know (FAQ)

- **Can I back up multiple phones to the same vault?**
  Yes. Each snapshot is tagged with your device identity (and you can bind a verified hardware `device_id` in the phone app's Settings) so snapshots from different phones—even the same phone model—stay cleanly separated.
- **Why are some carrier 5G/RCS messages or bank OTP texts missing from SMS backup?**
  On non-root Android, third-party apps can only read standard `content://sms` messages. Carrier 5G/RCS chats and certain OEM-protected OTP messages stay isolated in system/OEM sandboxes.
- **Why can't wireless `mTLS` backup read `Android/data` or `Android/obb`?**
  Android restricts normal apps from accessing `Android/data` and `Android/obb` without root/ADB. DroidShadow automatically preserves your latest ADB-captured `Android/data` and `Android/obb` entries across wireless snapshots so nothing disappears from your timeline.
- **What happens if I forget my vault passphrase?**
  There is **no backdoor or password reset**. Your passphrase derives the encryption key in memory and is never stored anywhere—please keep it in a password manager.

---

## For Power Users & Developers

<details>
<summary><strong>CLI Usage (Start Server / Headless / Scripts / Cron)</strong></summary>

```bash
# 0. Start the local server from CLI (Web UI + HTTP API + /mcp + LAN mTLS :8766)
./droidshadow desktop                                     # Start & auto-open browser (single-instance)
./droidshadow serve                                       # Start foreground server on 127.0.0.1:8765 (unlock vault in Web UI)
./droidshadow serve --addr 127.0.0.1:8765 --no-ui         # API + /mcp only (add --token <secret> or --tls-addr off as needed)

# 1. Inspect running daemon & connected devices (JSON-friendly for scripts/agents)
./droidshadow status --json
./droidshadow devices --json
./droidshadow snapshots --json                            # Auto-attaches to running unlocked server (no passphrase needed)

# 2. Initialize an encrypted vault
export DROIDSHADOW_PASSWORD="your-strong-passphrase"
./droidshadow init --repo ~/Backups/MyPhone.shadowrepo

# 3. Run initial full or incremental USB/Wi-Fi ADB backup
./droidshadow backup-adb --repo ~/Backups/MyPhone.shadowrepo

# 4. Back up any local PC directory into the same encrypted vault
./droidshadow backup-dir --repo ~/Backups/MyPhone.shadowrepo --src ~/Documents/Notes

# 5. List snapshots directly from a vault on disk
./droidshadow snapshots --repo ~/Backups/MyPhone.shadowrepo --json

# 6. Export installed app inventory or device info as JSON
./droidshadow export-structured --repo ~/Backups/MyPhone.shadowrepo --kind installed_apps

# 7. Start server pre-unlocked with a specific vault
./droidshadow serve --repo ~/Backups/MyPhone.shadowrepo --addr 127.0.0.1:8765

# 8. Restore the latest snapshot to a local directory
./droidshadow restore --repo ~/Backups/MyPhone.shadowrepo --snapshot latest --dest ~/RestoredPhone

# 9. Verify vault or snapshot integrity in memory (zero disk writes)
./droidshadow verify --repo ~/Backups/MyPhone.shadowrepo
./droidshadow verify --repo ~/Backups/MyPhone.shadowrepo --snapshot latest --json

# 10. Prune older snapshots and compact unreferenced pack chunks
./droidshadow gc --repo ~/Backups/MyPhone.shadowrepo --keep-last 5
```

On Windows PowerShell, replace `./droidshadow` with `.\droidshadow.exe` and use `$env:DROIDSHADOW_PASSWORD = "your-strong-passphrase"`.

</details>

<details>
<summary><strong>AI Agents Integration (Built-In MCP HTTP & Stdio Server + JSON CLI)</strong></summary>

DroidShadow ships a zero-dependency pure-Go **Model Context Protocol (MCP)** server supporting **both loopback Streamable HTTP (`http://127.0.0.1:8765/mcp`, recommended & install-path independent)** and **stdio (`droidshadow mcp`)**, plus a daemon-attached JSON CLI (`droidshadow status --json`, `droidshadow devices --json`, `droidshadow snapshots --json`), so **Claude Desktop, Claude Code, Cursor, Windsurf, Antigravity, Codex, and terminal agents** can safely inspect and operate your local backups.

- **One-Click Setup**: Open DroidShadow **Settings → AI Agents (MCP & CLI)** to copy the ready-to-paste **MCP HTTP**, **MCP Stdio**, or **Claude Code CLI** snippet. For stdio clients, DroidShadow automatically maintains an app-private stable symlink (`os.UserConfigDir()/DroidShadow/bin/droidshadow`, never touching system `PATH`) across app relocations and deletes it automatically if AI Agent access is disabled.
- **Tiered Privacy Guardrails (L0–L3)**:
  - **L0 Read-Only**: Status, connected ADB & paired mTLS devices, snapshot metadata, file path search, zero-disk integrity verify, and read-only GC previews (zero PII).
  - **L1 Safe Operations**: Incremental ADB backups, Companion sync, Wi-Fi ADB reconnect/restart, exclude rules, and non-destructive local (`skip` only, system/credential paths blocked) or Safe Sandbox (`/sdcard/DroidShadow_TestRestore/`) exports.
  - **L2 Personal Data (Off by Default)**: Opt-in per-category queries (`contacts`, `sms`, `call_logs`, `calendar`, max 50 records) with unconditional SMS OTP masking.
  - **L3 Human-Only**: Vault passphrase unlock, snapshot deletion, destructive GC compaction, live `/sdcard` overwrite, and paired device revocation are never exposed to AI agents.
- **Portable Agent Skill**: See [integrations/agent-skill/SKILL.md](integrations/agent-skill/SKILL.md).

</details>

<details>
<summary><strong>Build from Source (Go, React Web UI, macOS App, Android APK)</strong></summary>

**Prerequisites**: Go 1.27+, Node.js 22+ (only if rebuilding `web/`), Android Platform Tools (`adb`), and JDK 17+ / Android SDK Platform 36 (for `android/`).

- **Web UI**:
  ```bash
  cd web && npm install && npm run build
  ```
- **Server Binary**:
  ```bash
  cd server && go build -o ./bin/droidshadow ./cmd/droidshadow
  ./bin/droidshadow
  ```
- **macOS Menu Bar App** (requires Xcode Command Line Tools):
  ```bash
  ./scripts/build_macos_app.sh [--adb /path/to/adb]
  open build/DroidShadow.app
  ```
- **Android Companion APK**:
  ```bash
  ./scripts/build_android_apk.sh --debug             # Build debug APK
  ./scripts/build_android_apk.sh --debug --install   # Build & install via adb
  ./scripts/build_android_apk.sh --init-keystore     # Generate release keystore once
  ./scripts/build_android_apk.sh --release           # Build signed release APK
  ```

</details>

<details>
<summary><strong>Repository Structure & Technical Docs</strong></summary>

```text
DroidShadow/
├── android/               # Android Companion App (Kotlin + Jetpack Compose)
├── integrations/          # Portable AI agent skill (SKILL.md)
├── docs/
│   ├── ARCHITECTURE.md         # System map & module responsibilities
│   ├── ROADMAP.md              # Active focus, stage checklist & next actions
│   ├── SECURITY_BOUNDARIES.md  # Trust zones, crypto, privilege & recovery invariants
│   ├── PROTOCOL.md             # HTTP/mTLS v1 synchronization protocol
│   └── VERIFICATION.md         # Test, i18n parity & restore-drill gates
├── key_decisions/              # Module-scoped ADRs (see key_decisions/INDEX.md)
├── dev_logs/                   # Chronological milestone & verification logs
├── macos/                      # Native macOS menu bar host (Swift / AppKit)
├── scripts/                    # Packaging scripts (macOS .app & Android APK)
├── server/                     # Go server (FastCDC repo, ADB transport, HTTP API, embedded Web UI)
└── web/                        # React 19 + TypeScript + Vite Web UI
```

- [Architecture & System Map](docs/ARCHITECTURE.md)
- [Active Roadmap](docs/ROADMAP.md)
- [Security & Risk Boundaries](docs/SECURITY_BOUNDARIES.md)
- [HTTP v1 Sync Protocol Specification](docs/PROTOCOL.md)
- [Verification Matrix](docs/VERIFICATION.md)
- [Key Decisions Index (ADRs)](key_decisions/INDEX.md)

</details>

---

## Planned Roadmap

- Optional Shizuku integration (`Android/data`, `Android/obb`) and native Windows / Linux system tray wrappers (see [docs/ROADMAP.md](docs/ROADMAP.md) for stage exit criteria and next actions).

## License

This project is licensed under the [MIT License](LICENSE).

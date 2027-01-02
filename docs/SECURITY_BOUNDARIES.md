# Security & Risk Boundaries

Authoritative ERM security invariants for DroidShadow. No feature, refactor, or UX shortcut may weaken these boundaries without an explicit ADR update in `key_decisions/`.

## 1. Trust Zones & Data Classification

| Zone | Scope | Rules |
| :--- | :--- | :--- |
| **Loopback Host (`127.0.0.1`)** | Desktop Web UI, local CLI, `adb reverse` tunnel | Trusted for vault unlock/lock, local restore, sandbox cleanup, and on-demand drill previews. |
| **Authenticated LAN mTLS (`:8766`)** | Paired Android Companion with non-revoked X.509 client cert | Permitted for backup sessions, excludes/prefs sync, device identity check, and snapshot restore; **excluded** from loopback-only host operations; Companion omits `Authorization: Bearer` on mTLS `https://` requests and sources the LAN URL strictly from locally pinned `MTLSStore` / `ca_fp`-verified mDNS (never from ADB Intent extras). |
| **Untrusted LAN / External Input** | Unpaired peers, remote `/sdcard` paths, user globs, Intent extras | Rejected on mTLS routes; paths validated against traversal; ADB shell arguments POSIX single-quoted (`ShellQuote`) and flag-injection checked. |

- **Secret & PII Handling**:
  - Vault passphrases are **never** persisted to disk (`app.json`, `runtime.json`, logs, or env snapshots) and are **never** accepted via MCP tools.
  - Decrypted personal data (`contacts`, `sms`, `call_logs`, `calendar`) is **never** written to plaintext temp files or drill reports on disk; AI agent access to these datasets (L2) is disabled by default and requires explicit per-category opt-in in Settings, with unconditional SMS OTP masking (not overridable by LLM arguments).
  - `DRILL_REPORT.md` stores aggregate counts/date spans/diff metrics only (zero message bodies, phone numbers, or names) and is auto-cleared on `vault/lock`, `vault/init`, `vault/unlock`, and `POST /api/v1/drill/clear`.
  - `data/adb_wifi_state.json` stores only the SHA-256 fingerprint of the host's public `adbkey.pub` (never private `adbkey` material); failed Wi-Fi ADB connect diagnostics inspect only a bounded 32 KiB tail of the local ADB daemon log and a 1.5s TCP probe to classify failures safely.

## 2. Cryptographic & Device Identity Invariants

- **Vault At-Rest Encryption**: Random 256-bit master key wrapped with Argon2id (`t=3, m=64 MiB, p=4`) + AES-256-GCM bound to `repo_id` via AAD. Every chunk (`AAD = "chunk:" + hash`) and snapshot (`AAD = "snapshot:" + id`) uses AES-256-GCM with fresh 96-bit nonces.
- **Zero-Trust LAN mTLS**: Local ECDSA P-256 CA + dynamic LAN SAN server certs (`GetConfigForClient` / `GetCertificate`); 5-minute single-use QR pairing token (`droidshadow://pair?...`) with pinned CA SHA-256 fingerprint (`ca_fp`) and immediate per-device revocation (`DELETE /api/v1/pair/devices/{id}`).
- **Strict Two-Tier Hardware Identity (No Fuzzy Fallback)**:
  - PC ADB resolves `ro.serialno` / `ro.boot.serialno` (failing cleanly on ephemeral `IP:port` if serial lookup fails after retries).
  - Android `DeviceIdentityStore` (`allowBackup="false"`) uses PC-verified `hardware_device_id` when bound, else per-install `${manufacturer}-${model}-${6hex}`.
  - Every hardware ID bind/mismatch on Android requires explicit user confirmation (`AlertDialog`).
  - `resolveBaseline` enforces strict exact ID matching with **no model-based fuzzy fallback**, preventing two identical phone models from cross-contaminating baselines or personal datasets.

## 3. Privilege, Endpoint & Sandbox Guardrails

| Capability / Surface | Minimum Scope Allowed | Enforcement / Guardrail | Revocation / Recovery |
| :--- | :--- | :--- | :--- |
| Inline decrypted file preview (`?inline=1`) | Single requested snapshot file | `X-Content-Type-Options: nosniff` + `Content-Security-Policy: default-src 'none'; sandbox` | Stateless stream |
| Drill preview & sanitized report (`GET /api/v1/drill/preview/{kind}`) | Loopback host only, bounded ~30-record sample in memory | `isLoopbackRemote` guard; zero disk writes | Auto-cleared on vault lock/unlock/init or `/drill/clear` |
| ADB device identity (`GET /api/v1/adb/device-identity`) | Loopback or authenticated mTLS | `isLoopbackOrMTLS`; returns `409` if multiple ADB devices attached | N/A |
| Safe Sandbox cleanup (`POST /api/v1/adb/cleanup-sandbox`) | Strict child dirs under `/sdcard/DroidShadow_TestRestore/` | Loopback-only + `adb.ValidateSandboxPath` whitelist before `rm -rf` | Confined; optional `.nomedia` isolation |
| Smart Hybrid Wireless Sync (`POST /api/v1/sessions/{id}/hybrid/{ack,decline,complete}` + managed session mutations) | Wireless ADB devices with paired LAN mTLS + confirmed `hardware_device_id` + `MANAGE_EXTERNAL_STORAGE` (USB always stays 100% wired) | Strictly requires non-revoked LAN mTLS (`isAuthorizedMTLS`) + 128-bit ADB-delivered `hybrid_session_id` + cert SHA-256 pinning across all Phase A calls; Android Companion strictly validates `hybrid_session_id` against `^[0-9a-fA-F]{32}$` at the Intent, ViewModel, and HTTP client boundaries before issuing any mTLS request (preventing third-party Intent path/fragment injection); server rejects `/commit`, `Android/data\|obb`, and ADB-owned `device_info`/`installed_apps` writes in Phase A; zero LAN URLs/tokens in ADB Intent extras | Live cert revocation halts Phase A immediately; `POST /api/v1/adb/backup/cancel` marks session `409 session_canceled` |
| ADB file push restore (`adb.RestoreToDevice`) | Confined strictly to `/sdcard` or `/storage/emulated/0` | Path-traversal rejection + optional dry-run diff & `df -k` free-space check | Safe Sandbox rehearsal first |
| Android SMS/Contacts/Calls/Calendar | Public `ContentResolver` APIs only; explicit runtime permissions | No root/OEM private DB bypasses; transparent UI notice for 5G Messages (RCS) & OEM-restricted OTP; temporary `RoleManager.ROLE_SMS` only during SMS restore | User restores default SMS app after restore |
| Cross-platform `adb` lookup | Bundled executable-relative binary or local `PATH` | Zero runtime downloads from `dl.google.com` | OS-aware manual install guide in Web UI |
| Local AI Agent MCP / policy API (`POST /mcp`, `droidshadow mcp`, `/api/v1/agent/*`) | Strict loopback only (`!r.TLS && isLoopbackRemote`); `/mcp` additionally enforces loopback `Host` (anti-DNS-rebinding) & `Origin` (anti-CSRF); tiered L0/L1/L2 scopes | Live server-side `agent_policy.json` check per call (corrupt file fails closed); L1 local export blocks root/system/credential dirs and enforces `conflict: "skip"`; L2 off by default + max 50 records + unconditional SMS OTP masking; L3 (unlock, delete, GC, live `/sdcard` overwrite, revoke) never exposed | Instant toggle off in Settings -> AI Agents (also removes `bin/droidshadow` symlink) |
| Graceful server shutdown (`POST /api/v1/system/shutdown`) | Opt-in (`desktop` mode or `serve --allow-shutdown`) | `403` when disabled; `409` while backup is active; `CloseSSE()` before HTTP/TLS shutdown | Restart app/binary |

## 4. Failure Modes & Fail-Safe Defaults

| Failure Scenario | Required Behavior | User Signal |
| :--- | :--- | :--- |
| Vault locked on protected API call | Fail closed (`423 Locked`, `vault_locked`); keep `400` for bad passphrase and `401` strictly for `--token` auth | Vault Gate unlock prompt |
| Wireless ADB disconnect / `exit status 255` / half-open socket | Bounded retry (`max_retries=3`, `5s` per reconnect op, force-disconnect stale `host:port`, `DiscoverMDNS` fallback); if exhausted, save `incomplete: true` partial snapshot (skipped by `GetSnapshot("latest")`) | Live amber retry countdown / interrupted badge |
| Truncated ADB remote scan (missing `__DS_SCAN_EOF__:<rc>` sentinel, signal exit `>=128`, or fatal disconnect with non-empty stdout) | Fail closed with `io.ErrUnexpectedEOF` / disconnect error and trigger `scanRemoteFilesWithRetry`; never commit a truncated scan as a complete baseline snapshot | Live retry banner or explicit scan failure error |
| Wireless ADB `adb reverse` tunnel stall/timeout during Companion sync or restore | Server probes wireless transport pre-trigger (healing only if unresponsive), emits `--ez prefer_lan true` (omitting `--ei server_port` if `adb reverse` fails), and runs a bounded `3m` `adb reverse` auto-heal watchdog (canceled on new commit, active backup/restore/drill, vault lock, ADB restart, or shutdown); Companion sends `Connection: close` on loopback, prioritizes locally pinned LAN mTLS (`:8766`), fails over across transports with mDNS rediscovery, retries with bounded `2s/4s/8s` backoff, and restricts `409` commit-retry recovery strictly to `snap.device_id == devId` | Seamless completion over direct LAN mTLS or visible `Reconnecting (n/3)` auto-recovery over healed `adb reverse` |
| Smart Hybrid Wireless Sync decline, timeout, revocation, or mid-transfer cancel | Pre-upload decline (`missing_storage_permission`, `identity_unbound`, `identity_mismatch`, `companion_busy`, `not_paired`) or `12s` handshake timeout falls back transparently to full Wi-Fi ADB (`transport_mode: "wifi_adb_fallback"`); user cancel immediately marks `409 session_canceled` and never falls back; mid-Phase A or Phase B failure/cancel after real upload progress persists an `incomplete: true` partial snapshot (`Tags: ["hybrid-wireless", "interrupted"]`) | Unified `adb_backup` phase/fallback telemetry in Web UI across 8 locales; zero wasted chunks on retry |
| Per-file permission denial on `/sdcard` (`Android/data` WAL/SHM) | Framed `__DS_ERR__:<msg>` header check aborts file before chunking; record warning, never write error text as chunk data | Clickable scan warnings modal |
| Wireless snapshot missing ADB-only assets | Inherit prior complete baseline's `Android/data`, `Android/obb`, personal datasets, `installed_apps`, and `homescreen_pages` | Transparent snapshot stats |
| Unresponsive zombie Wi-Fi ADB endpoint | Hide after 4 consecutive failed probes (`~32s`); allow **Restart ADB Server** (`409` if backup/restore active) | Live Devices Hub status |
| Host `adbkey` rotated or phone revoked wireless auth (`SSLV3_ALERT_CERTIFICATE_UNKNOWN`) | Classify `POST /api/v1/adb/connect` failure via TCP reachability + bounded ADB log tail as `pairing_required` (with mDNS `pairing_address` if active); surface `adb_key_changed` in `/api/v1/adb/mdns` until acknowledged by a successful pair/connect | Actionable re-pair diagnostic card with auto-reconnect + proactive key-change banner |
| Missing/disabled AI agent tier or corrupt `agent_policy.json` | Fail closed (`policy_denied`); unreadable/corrupt `agent_policy.json` disables all L0/L1/L2 tiers rather than falling back to defaults | Structured `policy_denied` error to agent; Settings -> AI Agents toggles |

## 5. Non-Destructive Verification & Restore Drills

- **Zero-Disk Cryptographic Verify (`repo.Verify` / `droidshadow verify`)**: Streams every referenced chunk through AES-256-GCM decryption, Zstd decompression, and BLAKE3 verification into `io.Discard`.
- **In-Memory Personal Data Readability Drill**: Validates 100% of structured datasets into a byte counter (`countWriter`) without writing plaintext to disk.
- **Read-Only Target Diff (`DryRunLocalRestore` / `DryRunRestoreToDevice`)**: Computes `size + BLAKE3` conflict counts and `df -k` free space without mutating target directories.
- **Confined Physical Device Rehearsal**: One-click **Safe Sandbox** restores to `/sdcard/DroidShadow_TestRestore/<short-id>` with optional `.nomedia` and whitelist-checked cleanup.

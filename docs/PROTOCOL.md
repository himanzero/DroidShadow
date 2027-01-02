# DroidShadow HTTP v1 Protocol Specification

## 1. Transport & Authentication

- **USB & ADB Channel (`adb reverse` / `adb exec-out`)**:
  - **Server-initiated ADB pull**: The PC server enumerates files using device-side `find ... \( ... \) -prune -o -type f -print0 | xargs -0 -n 100 stat -c '%s %Y %a %n'; rc=$?; printf '__DS_SCAN_EOF__:%d\n' "$rc"; exit "$rc"` (with wireless disconnect retry). Missing `__DS_SCAN_EOF__:<rc>` markers, remote signal termination (`rc >= 128`), or fatal ADB disconnects fail closed with `io.ErrUnexpectedEOF` / transport error so truncated scans retry cleanly and are never committed as complete baselines. Over USB, files stream via framed `adb -s <serial> exec-out` (`sh -c 'if err=$( ( : <"$1" ) 2>&1 ); then printf "__DS_OK__\n"; cat -- "$1" 2>/dev/null; else printf "__DS_ERR__:%s\n" "$err"; exit 1; fi' _ <path>`) behind an idle-read watchdog (`60s`). Over Wireless ADB, files transfer via `adb pull` (ADB sync protocol) into a per-file temporary directory monitored by an `os.Stat` size-growth watchdog (`30s`) and cleaned up on close. Wireless ADB defaults to `concurrency=1`, prefers direct `host:port` over `_adb-tls-connect._tcp`, and retries disconnects/timeouts (`max_retries=3`, `base=2s`, emitting `retry` metadata in `adb_backup` SSE events) via `5s`-bounded `Disconnect` + `Connect` + `ProbeDevice` -> `DiscoverMDNS` -> online `ListDevices` mDNS fallback.
  - **Companion-initiated USB / Hybrid sync**: Run `adb reverse tcp:8765 tcp:8765` so the Android companion app connects to `http://127.0.0.1:8765` over the physical USB cable using ephemeral in-memory base URL/token overrides. When triggered from a wireless ADB serial, the server probes the transport first (healing via `EnsureWirelessTransportReady` only if unresponsive), adds `--ez prefer_lan true` (omitting `--ei server_port` whenever `adb reverse` fails), and starts a bounded `3m` `adb reverse` auto-heal watchdog (canceling on new session commit, competing ADB/restore/drill jobs, vault lock, ADB restart, or shutdown) to restore `adb reverse` for unpaired devices if wireless ADB stalls. On Android, loopback (`127.0.0.1`/`localhost`) requests send `Connection: close` to prevent stale Keep-Alive reuse across `adb reverse`, while `TransportRouter` orders paired LAN mTLS (`:8766`, omitting Bearer tokens) ahead of loopback on `prefer_lan=true`, fails over across transports (with mDNS rediscovery), retries transient connection/timeout/EOF errors with bounded exponential backoff (`2s -> 4s -> 8s`), and recovers `409 Conflict` on retried `commitSession` strictly by matching `device_id`.
- **LAN / Wireless Channel (Wi-Fi)**:
  - **Wireless ADB (Android 11+)**: Supported via `GET /api/v1/adb/mdns` (`adb mdns services`), `POST /api/v1/adb/pair`, and `POST /api/v1/adb/connect`.
  - **Smart Hybrid Wireless Sync (Stage 1.6, mTLS + Scoped Wi-Fi ADB)**: When `POST /api/v1/adb/backup` runs on a wireless ADB serial (physical USB serials ALWAYS stay 100% wired) with `hybrid_mode: "auto"` (default; `"adb_only"` forces pure Wi-Fi ADB), `include_companion: true`, `remote_root: "/sdcard"`, paired LAN mTLS, and Companion installed, the server pre-creates a managed hybrid session (128-bit `hybrid_session_id`, exact hardware-serial layered baseline, and `effectiveExcludes`) and launches `ACTION_HYBRID_SYNC` over ADB without `--ez auto_sync true`, server URLs, ports, or Bearer tokens. Companion verifies pairing, confirmed `hardware_device_id == hwID`, and `MANAGE_EXTERNAL_STORAGE` (independent of standalone `fileBackupEnabled`), then responds strictly over authenticated LAN mTLS (`POST /api/v1/sessions/{id}/hybrid/ack`, pinning its client cert SHA-256 for all session mutations, or `POST .../hybrid/decline` for immediate fallback; 12s timeout falls back for legacy APKs/unreachable LAN). Phase A streams personal data + non-sandbox `/sdcard` files (`FileBackupScanner.scanAll`, rejecting `Android/data/` & `Android/obb/` server-side) over pure mTLS (`mtlsOnly`, mDNS rediscovery, foreground `HybridSyncService` guard) and signals `POST .../hybrid/complete` (managed sessions reject `/commit` and stay isolated from `wireless_sync` SSE while mirroring live `hybrid_handshake`/`hybrid_mtls`/`hybrid_adb_scoped` phases and `transport_mode`/`fallback_reason` into `adb_backup` SSE). Phase B scans/pulls strictly `/sdcard/Android/data` and `/sdcard/Android/obb` via scoped Wi-Fi ADB (preserving `__DS_SCAN_EOF__:<rc>`), collects `installed_apps`, `device_info`, and post-Phase-A `homescreen_pages`, and commits one single immutable atomic snapshot (`Source: "adb"`, `Tags: ["hybrid-wireless"]`). Canceling never falls back; mid-transfer failure/cancel after upload progress persists an `incomplete: true` partial snapshot.
  - **Companion HTTP Sync**: Connects to `http://<PC_LAN_IP>:<PORT>` (when the server is bound with `--addr 0.0.0.0:8765`).
  - **LAN mTLS (`--tls-addr 0.0.0.0:8766`)**:
    - Web UI calls `POST /api/v1/pair/start` to issue a 5-minute single-use pairing token and render `droidshadow://pair?url=<https-url>&fp=<ca-sha256-hex>&token=<token>`.
    - The Companion app scans the QR code, pins the CA SHA-256 fingerprint during TLS handshake, generates an ECDSA P-256 keypair, and calls `POST /api/v1/pair/exchange` with its SPKI public key to obtain a signed X.509 client certificate + CA PEM.
    - Subsequent LAN requests over `--tls-addr` authenticate directly via the verified, non-revoked mTLS client certificate (`tlsauth.IsCertAuthorized`) without requiring `--token`.
    - **mDNS Auto-Discovery (`_droidshadow._tcp.local.`)**: The server advertises its mTLS port with a `ca_fp=<ca-sha256-hex>` TXT record and dynamically refreshes server certificate SANs when host LAN IPs change; the paired Companion app uses Android `NsdManager` (`LanDiscovery`) to match `ca_fp` against its pinned CA fingerprint and automatically update its cached LAN `server_url` when the PC's DHCP IP changes.
- **Bearer Token Auth**:
  - Over plaintext HTTP, when the server starts with `--token <secret>`, all `/api/v1/*` endpoints (except `GET /api/v1/health`) require `Authorization: Bearer <secret>`.

---

## 2. Backup Session Lifecycle (`/api/v1/sessions/*`)

### Phase 1: Start Session (`POST /api/v1/sessions/start`)
- **Request** (`device_id` resolves strictly via two-tier identity: PC-verified hardware serial when bound, otherwise per-install `${manufacturer}-${model}-${6hex}` fallback):
  ```json
  {
    "device_id": "X6SERIAL",
    "device_model": "OPPO Find X6 Pro",
    "android_version": "14",
    "last_snapshot_id": "latest"
  }
  ```
- **Response (`200 OK`)**:
  ```json
  {
    "session_id": "<24-char-hex>",
    "repo_id": "<repo-id>",
    "baseline_id": "<snapshot-id-or-empty>",
    "chunker": { "min_size": 524288, "avg_size": 1048576, "max_size": 4194304 },
    "hash_algorithm": "blake3"
  }
  ```

### Phase 2: Manifest Diff (`POST /api/v1/sessions/{id}/manifest`)
- **Request**:
  ```json
  {
    "files": [
      {
        "path": "DCIM/Camera/IMG_20261120_001.jpg",
        "size": 4521980,
        "mtime_ns": 1795183200000000000,
        "mode": "0644"
      }
    ]
  }
  ```
- **Response (`200 OK`)**: `{ "unchanged": [...], "need_upload": [...] }` — entries matching the baseline snapshot's `(size, mtime_ns)` are reused automatically (also matching second-precision ADB `mtime_ns` against millisecond-precision Android `mtime_ns` when whole seconds match).

### Phase 3: Chunk Deduplication & Upload
1. **Check Existing Chunks (`POST /api/v1/chunks/exists`)**:
   - Request: `{ "hashes": ["<64-hex-blake3>", ...] }`
   - Response: `{ "missing": ["<64-hex-blake3>", ...] }`
2. **Upload Missing Chunk (`PUT /api/v1/chunks/{hash}`)**:
   - Raw chunk bytes in request body (up to `chunker.max_size`); server verifies BLAKE3 hash, compresses with Zstd (if smaller), encrypts with AES-256-GCM, and seals into a pack.
3. **Register File Entries (`POST /api/v1/sessions/{id}/files`)**:
   - Associates validated relative paths with ordered chunk hashes.

### Phase 4: Structured Datasets (`POST /api/v1/sessions/{id}/structured/{kind}`)
- Streams raw JSON payload (up to 128 MiB) for a validated dataset `kind` (`^[a-zA-Z0-9._-]+$`). Server chunks, deduplicates, compresses, and encrypts the stream, returning a `repo.BlobRef`.
- **Standard Dataset Kinds & JSON Schemas**:
  - `device_info`: `{ serial, manufacturer, model, market_name, android_version, sdk_int, fingerprint }`
  - `installed_apps`: `[{ package_name, version_code, installer, is_system }]`
  - `contacts`: `[{ id, display_name, phones, emails, organization, title, nickname, addresses, websites, events, note }]`
  - `sms`: `[{ id, thread_id, address, body, date_ms, type, read }]`
  - `call_logs`: `[{ id, number, cached_name, type, date_ms, duration_sec }]`
  - `calendar`: `[{ id, calendar_name, title, location, start_ms, end_ms, all_day, rrule }]`

### Phase 5: Commit Snapshot (`POST /api/v1/sessions/{id}/commit`)
- **Request**: `{ "tags": ["android-companion", "personal-data"] }`
- **Response (`200 OK`)**: Immutable `repo.Snapshot` object with `id`, `stats` (`total_files`, `new_chunks`, `reused_chunks`, `dedup_saved_bytes`, `duration_ms`), `structured` blob references, and optional interruption metadata (`incomplete`, `skipped_files`, `interrupt_reason`).
- **Inheritance & Safety**:
  - When a non-interrupted wireless session commits files, it automatically preserves `Android/data/` and `Android/obb/` entries, prior personal `structured` datasets (`contacts`, `sms`, `call_logs`, `calendar`), `installed_apps` (app inventory), and `homescreen_pages` (launcher layout screenshots) from the latest complete baseline snapshot (with same-device history fallback for `installed_apps` and `homescreen_pages` when missing from the direct baseline) so sandboxed/ADB-only assets are never dropped.
  - `GetSnapshot("latest")` skips `incomplete: true` snapshots, while ADB `resolveBaseline` uses strict exact ID matching (`DeviceID`, `AltDeviceIDs`, `transportSerial`, `extractMDNSSerial`) with **no model-based fuzzy fallback** (preventing same-model devices from cross-contaminating baselines), layering the newest complete `adb` snapshot beneath a newer `protocol-v1` complete snapshot for hardware-bound devices and overlaying any newer `incomplete` snapshots oldest-to-newest to avoid re-pulling already-transferred files or losing `Android/data|obb` baselines.

---

## 3. Vault, ADB, Snapshot & System Endpoints

| Method & Path | Purpose | Status |
| :--- | :--- | :--- |
| `GET /api/v1/health` | Server version, vault state, `can_shutdown`, cipher/chunker config | Implemented |
| `GET /api/v1/events` | Server-Sent Events (SSE) stream for `adb_backup`, `restore_state`, `drill_state`, `adb_devices`, `adb_prefs`, `wireless_sync`, and `snapshot_committed` | Implemented |
| `GET /api/v1/vault/status` & `inspect` | Desktop vault state, recent vaults, path inspection | Implemented |
| `POST /api/v1/vault/{init,unlock,lock}` | Initialize, unlock, or lock the encrypted vault | Implemented |
| `DELETE /api/v1/vault/recent` | Remove a path from the `recent_repos` list without deleting disk files | Implemented |
| `POST /api/v1/vault/gc` | Prune snapshots (`keep_last`) and compact unreferenced pack chunks (`dry_run` optional) | Implemented |
| `GET /api/v1/snapshots` & `/{id}` | List lightweight snapshot summaries (omitting `files` unless `?include_files=1`) or fetch full snapshot manifest by ID (supports `latest`) | Implemented |
| `DELETE /api/v1/snapshots/{id}` | Delete a snapshot manifest by ID | Implemented |
| `GET /api/v1/snapshots/{id}/file` | Decrypt & stream file (`?inline=1` or `?download=1`) | Implemented |
| `POST /api/v1/snapshots/{id}/zip` | Decrypt & stream full snapshot or selected paths/folders as an `application/zip` archive | Implemented |
| `POST /api/v1/snapshots/{id}/restore` | Start async full or selective restore to a loopback local PC folder (`local`) or attached phone (`adb`, `/sdcard` confined, optional `write_nomedia` inside `/sdcard/DroidShadow_TestRestore/`), with size pre-filtered BLAKE3 hash deduplication and `skip`/`overwrite` conflict policy | Implemented |
| `GET /api/v1/restore/status` & `POST .../cancel` | Poll or cancel the active background restore job (also pushed over SSE `restore_state`) | Implemented |
| `POST /api/v1/vault/verify` | Start async zero-disk vault-wide or single-snapshot (`snapshot_id`) cryptographic chunk/file/structured integrity verification | Implemented |
| `POST /api/v1/snapshots/{id}/dry-run` | Start async zero-write restore drill: chunk/file BLAKE3 verification, streaming in-memory structured Markdown extraction check, and optional read-only `local`/`adb` conflict & free-space diff | Implemented |
| `GET /api/v1/drill/status`, `POST /api/v1/drill/{cancel,clear}` | Poll, cancel, or clear the active verify/dry-run drill job and zero its cached sanitized `DRILL_REPORT.md` (also cleared automatically on `vault/lock`, `vault/init`, and `vault/unlock`; pushed over SSE `drill_state`) | Implemented |
| `GET /api/v1/drill/preview/{kind}` | Loopback-only (`isLoopbackRemote`) on-demand retrieval of cached sanitized `report` (`DRILL_REPORT.md`) or a bounded ~30-record in-memory Markdown sample (`?snapshot_id=...&seed=...`) for a structured dataset without disk writes | Implemented |
| `POST /api/v1/adb/cleanup-sandbox` | Loopback-only removal (`rm -rf`) strictly confined to child paths beneath `/sdcard/DroidShadow_TestRestore/` | Implemented |
| `GET /api/v1/snapshots/{id}/structured/{kind}` | Decrypt & stream structured JSON dataset | Implemented |
| `GET /api/v1/snapshots/{id}/homescreen/{index}` | Decrypt & stream captured homescreen layout screenshot (`image/png`) by page index | Implemented |
| `GET /api/v1/adb/devices` | List attached USB / Wireless ADB devices (USB sorted first) with `transport`, model info, `host_os`, `host_arch`, `adb_path`, `default_excludes`, `companion_apk_available`, and `companion_apk_name` | Implemented |
| `GET /api/v1/adb/device-identity` | Loopback/mTLS-restricted (`isLoopbackOrMTLS`, works even when vault is locked) lookup of the uniquely attached ADB device's hardware serial & display model deduplicated across USB/Wi-Fi transports: `200 OK` (`{"hardware_device_id", "device_model"}`), `404` (`code: "no_adb_device"`), or `409` (`code: "multiple_adb_devices"`) | Implemented |
| `GET /api/v1/adb/screen-state` | Check whether the target ADB device screen is currently unlocked (`{ serial, unlocked }`) prior to homescreen layout capture | Implemented |
| `GET /api/v1/adb/mdns` | Discover LAN Wireless Debugging endpoints via `adb mdns services`, auto-recovering stale macOS mDNS caches and reporting host `adbkey.pub` fingerprint rotation (`adb_key_changed`, `adb_key_fingerprint`) persisted in `data/adb_wifi_state.json` | Implemented |
| `POST /api/v1/adb/{pair,connect,disconnect}` | Pair (`IP:Port` + code), connect, or disconnect Wireless ADB; `connect` failures return structured diagnostic codes (`pairing_required`, `port_refused`, `network_unreachable`) and `details` (`suggested_address`, `pairing_address`, `tcp_reachable`, `tls_cert_rejected`), while successful `pair`/`connect` acknowledges the current `adbkey.pub` fingerprint | Implemented |
| `POST /api/v1/adb/restart-server` | Restart local `adb` daemon (`kill-server` + `start-server`), clear stale Wi-Fi probe caches, and push refreshed `adb_devices` over SSE (guarded with `409` while backup/restore is running) | Implemented |
| `GET / PUT /api/v1/adb/excludes` | Read, persist (`data/excludes.json`), and sync unified Glob exclude rules (`{ serial, exists, excludes, updated_at, ok, pushed_to_device }`) over HTTP/mTLS (auto-resolving live ADB when available without failing when no ADB device is attached) | Implemented |
| `GET / PUT /api/v1/adb/prefs` | Read, persist (`data/adb_prefs.json`), and bidirectionally sync ADB backup preferences (`{ serial, exists, capture_homescreen, updated_at, ok, pushed_to_device }`) over HTTP/mTLS, ADB `ACTION_SYNC_ADB_PREFS` broadcast, and live `adb_prefs` SSE events | Implemented |
| `POST /api/v1/adb/install-companion` | Install bundled companion APK (preferring signed release over debug) or an uploaded `multipart/form-data` `.apk` file, configure `adb reverse` tunnel, and include resolved `hardware_device_id` / `device_model` in response JSON when available | Implemented |
| `POST /api/v1/adb/sync-companion` | Configure `adb reverse` (omitting `--ei server_port` if reverse fails) and launch Companion `ACTION_SYNC_NOW` over ADB (`--ez structured_only true` on post-ADB auto-sync, `--ez prefer_lan true` on wireless ADB serials, plus `--es hardware_device_id` and `--es hardware_device_model` extras) | Implemented |
| `POST /api/v1/adb/restore-companion` | Configure `adb reverse` (omitting `--ei server_port` if reverse fails) and launch Companion `ACTION_RESTORE_PERSONAL` for selected snapshot/datasets (`contacts`, `sms`, `call_logs`, `calendar`, `--ez prefer_lan true` on wireless ADB serials, plus `--es hardware_device_id` and `--es hardware_device_model` extras) | Implemented |
| `POST /api/v1/sessions/{id}/hybrid/{ack,decline,complete}` | Strictly mTLS-authenticated, cert-pinned handshake, fast fallback decline, and Phase A completion endpoints for PC-managed Stage 1.6 Smart Hybrid Wireless Sync sessions | Implemented |
| `POST /api/v1/adb/backup`, `GET .../status`, `POST .../cancel` | Start, poll, or cancel async ADB incremental backup (supporting `hybrid_mode: "auto" | "adb_only"`, reporting `transport_mode`/`fallback_reason`, preferring direct `host:port` over mDNS TLS-connect, syncing `excludes.json` and `adb_prefs.json` when omitted while honoring explicit request overrides), with layered `adb` + `protocol-v1` baseline reuse | Implemented |
| `POST /api/v1/pair/start` | Generate a 5-minute single-use mTLS QR pairing URI (`droidshadow://pair?...`) | Implemented |
| `POST /api/v1/pair/exchange` | Exchange a pairing token + client SPKI public key for a signed X.509 client cert | Implemented |
| `GET /api/v1/pair/devices` | List paired mTLS companion devices, CA fingerprint, and LAN IPs | Implemented |
| `DELETE /api/v1/pair/devices/{id}` | Revoke a paired companion device's client certificate | Implemented |
| `GET / PUT /api/v1/agent/policy` | Loopback-only read/write of `data/agent_policy.json` controlling L0/L1/L2 AI agent tiers (works while vault is locked) | Implemented |
| `GET /api/v1/agent/config` | Loopback-only discovery of stable binary path (`bin/droidshadow` symlink), active `AgentPolicy`, and ready-to-paste MCP Streamable HTTP / Stdio / Claude CLI snippets | Implemented |
| `POST / DELETE /mcp` | Loopback-only MCP Streamable HTTP JSON-RPC 2.0 endpoint (enforces loopback `RemoteAddr`, `Host`, and `Origin` guards + optional Bearer token) | Implemented |
| `POST /api/v1/system/shutdown` | Opt-in graceful server shutdown (enabled in desktop / `--allow-shutdown`) | Implemented |

---

## 4. Protocol TODOs

- [x] **mTLS & QR Pairing**: Implemented ephemeral pairing token exchange (`POST /api/v1/pair/{start,exchange}`), CA fingerprint pinning, and X.509 client certificate issuance/revocation.
- [x] **WebSocket / SSE Progress Stream**: `GET /api/v1/events` streams live `adb_backup`, `restore_state`, `drill_state`, `adb_devices`, `adb_prefs`, `wireless_sync`, and `snapshot_committed` events.
  - **`wireless_sync` Event Schema**: Broadcast whenever a companion / protocol-v1 backup session starts, diffs a manifest, uploads chunks/files/structured datasets, commits, or times out into `"interrupted"` (5m inactivity watchdog persists an `incomplete: true` partial snapshot via `CommitIncomplete`, while `SessionManager` evicts stale sessions after 30m uncommitted / 10m committed TTL):
    ```json
    {
      "state": "syncing",
      "session_id": "<24-char-hex>",
      "device_id": "pixel-9-pro",
      "device_model": "Pixel 9 Pro",
      "phase": "chunks",
      "files_total": 42,
      "files_done": 18,
      "chunks_uploaded": 64,
      "bytes_uploaded": 50331648,
      "snapshot_id": "<snapshot-id-on-commit>",
      "updated_at": "2026-11-22T00:20:00Z"
    }
    ```
    `state` is `"idle"`, `"syncing"`, `"committed"`, or `"interrupted"`; `phase` progresses through `"start"`, `"manifest"`, `"chunks"`, `"files"`, `"structured"`, and `"committed"`. Phase transitions, file completion, structured uploads, and commits emit immediately; repeated chunk/file uploads are throttled to `250ms` to avoid flooding SSE consumers. Late-joining SSE clients immediately receive the active `wireless_sync` payload if a session is currently `"syncing"`.
- [x] **Server-Triggered Companion Sync**: `POST /api/v1/adb/sync-companion` (and `include_companion` on ADB backup) configures `adb reverse` and launches `ACTION_SYNC_NOW`.
- [x] **Companion Personal Data Restore Flow**: `POST /api/v1/adb/restore-companion` triggers `ACTION_RESTORE_PERSONAL` with `snapshot_id`, `kinds`, and optional per-dataset `record_ids` (registered as a short-lived `filter_id`); Companion fetches `GET /api/v1/snapshots` and `GET /api/v1/snapshots/{id}/structured/{kind}[?filter_id=...]` over `adb reverse` or mTLS and writes deduplicated Contacts, Call Logs, Calendar Events, and SMS (`RoleManager.ROLE_SMS` temporary default app flow) back into Android ContentProviders.
- [x] **Selective & Full-Snapshot Restore + ZIP Stream**: `POST /api/v1/snapshots/{id}/{restore,zip}` and `GET/POST /api/v1/restore/{status,cancel}` support loopback-confined local extraction and `/sdcard`-confined `adb push` recovery with `skip`/`overwrite` conflict handling and backup/GC concurrency locks (`409`).
- [x] **Zero-Footprint Restore Drill, Vault Verify & Safe Sandbox Cleanup**: `POST /api/v1/vault/verify`, `POST /api/v1/snapshots/{id}/dry-run`, `GET/POST /api/v1/drill/{status,cancel,clear,preview/{kind}}`, and `POST /api/v1/adb/cleanup-sandbox` provide strictly in-memory verification, bounded on-demand Markdown previews, read-only local/ADB conflict + free-space diffing, and whitelist-confined `/sdcard/DroidShadow_TestRestore/` cleanup.

---

## 5. Local AI Agent Protocol (`droidshadow mcp` & Daemon CLI)

- **Auto-Discovery (`runtime.json` & Stable Symlink)**: `droidshadow desktop` and `droidshadow serve` atomically write `os.UserConfigDir()/DroidShadow/runtime.json` (`{ "url", "pid", "started_at" }`, mode `0600`, zero secrets) and—when AI Agent access is enabled—refresh a stable app-private symlink at `os.UserConfigDir()/DroidShadow/bin/droidshadow` (skipping ephemeral `go run` / `go test` paths so existing links are preserved, and automatically removing the symlink and empty `bin/` dir whenever AI Agent access is disabled). `droidshadow mcp`, `droidshadow status`, and `droidshadow snapshots` (when `--repo` is omitted) resolve the active loopback daemon via `--server` -> `DROIDSHADOW_SERVER` -> `runtime.json` -> `127.0.0.1:8765`.
- **MCP Transports (Streamable HTTP `/mcp` & Stdio `droidshadow mcp`)**: Both transports share the exact same JSON-RPC 2.0 handler (`2025-03-26` / `2024-11-05`), 4 resources (`droidshadow://status`, `droidshadow://devices`, `droidshadow://policy`, `droidshadow://drill-report`), and 12 semantic tools:
  - **L0 Read-Only**: `droidshadow_status` (with compacted backup summary), `droidshadow_devices` (USB/Wi-Fi ADB, optional mDNS, and `paired_mtls` wireless devices), `droidshadow_snapshots`, `droidshadow_search_files`, `droidshadow_verify` (`verify`/`dry_run`/`status`; `cancel` requires L1), `droidshadow_gc_preview` (strictly `dry_run: true`).
  - **L1 Safe Operations** (gated by `policy.allow_operations`): `droidshadow_backup` (supports optional `hybrid_mode`, strips raw `snapshot.files` to `files_count`, maps `structured` to `structured_kinds`, caps `warnings` to 20), `droidshadow_sync_companion`, `droidshadow_wifi_adb`, `droidshadow_excludes`, `droidshadow_export` (`local` with `skip` conflict policy and system/credential dir blocklist, or `sandbox` under `/sdcard/DroidShadow_TestRestore/<sanitized-short-id>`), plus `droidshadow_verify` `cancel`.
  - **L2 Opt-In Sensitive** (disabled by default; gated by `policy.allow_sensitive_read` + `policy.sensitive_kinds`): `droidshadow_query_personal_data` (max 50 records, SMS OTP codes unconditionally masked and not overridable by LLM arguments).
  - **L3 Human-Only**: Vault unlock, snapshot deletion, destructive GC, live `/sdcard` overwrite, and mTLS device revocation are intentionally never exposed.

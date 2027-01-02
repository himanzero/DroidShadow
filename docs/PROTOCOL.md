# DroidShadow HTTP v1 Protocol Specification

> Owns wire, HTTP/mTLS v1, SSE, MCP, and CLI contracts. See `.agents/specgate.json` for version-bearing files and [SECURITY_BOUNDARIES.md](./SECURITY_BOUNDARIES.md) for trust zones, cryptographic invariants, and fail-safe threat models.

## 1. Versioning & Compatibility

- **Package & Server SemVer**: Tracked mechanically in `.agents/specgate.json` (`versionFiles`); exposed via `GET /api/v1/health` and MCP `initialize`.
- **Protocol v1 Compatibility**: `/api/v1/*` JSON responses are additive-only within `v0.x`; legacy Companion APKs degrade cleanly (e.g., `ACTION_HYBRID_SYNC` omits `--ez auto_sync true` and falls back after `12s`, and `pm list packages` falls back without `--show-versioncode`).

## 2. Transport & Authentication

- **USB & ADB Channel (`adb reverse` / `adb exec-out`)**:
  - **Server-initiated ADB pull**: Enumerates files via device-side `find ... \( ... \) -prune -o -type f -print0 | xargs -0 -n 100 stat -c '%s %Y %a %n'; rc=$?; printf '__DS_SCAN_EOF__:%d\n' "$rc"; exit "$rc"` (with wireless disconnect retry; fail-closed rules in [SECURITY_BOUNDARIES.md](./SECURITY_BOUNDARIES.md) §4). Over USB, files stream via framed `adb -s <serial> exec-out` (`sh -c 'if err=$( ( : <"$1" ) 2>&1 ); then printf "__DS_OK__\n"; cat -- "$1" 2>/dev/null; else printf "__DS_ERR__:%s\n" "$err"; exit 1; fi' _ <path>`) behind a `60s` idle-read watchdog. Over Wireless ADB, files transfer via `adb pull` (ADB sync protocol) into a per-file temporary directory monitored by a `30s` `os.Stat` size-growth watchdog and cleaned up on close. Wireless ADB defaults to `concurrency=1`, prefers direct `host:port` over `_adb-tls-connect._tcp`, and retries disconnects/timeouts (`max_retries=3`, `base=2s`, emitting `retry` metadata in `adb_backup` SSE events) via `5s`-bounded `Disconnect` + `Connect` + `ProbeDevice` -> `DiscoverMDNS` -> online `ListDevices` mDNS fallback.
  - **Companion-initiated USB / Wireless sync**: Runs `adb reverse tcp:8765 tcp:8765` so the Android Companion connects to `http://127.0.0.1:8765` using ephemeral in-memory base URL/token overrides. On wireless ADB serials, the server probes the transport first (healing via `EnsureWirelessTransportReady` only if unresponsive), adds `--ez prefer_lan true` (omitting `--ei server_port` whenever `adb reverse` fails), and starts a bounded `3m` `adb reverse` auto-heal watchdog. On Android, loopback (`127.0.0.1`/`localhost`) requests send `Connection: close`, while `TransportRouter` orders paired LAN mTLS (`:8766`, omitting Bearer tokens) ahead of loopback on `prefer_lan=true`, fails over across transports (with mDNS rediscovery), retries transient connection/timeout/EOF errors with bounded exponential backoff (`2s -> 4s -> 8s`), and recovers `409 Conflict` on retried `commitSession` strictly by matching `device_id`.
- **LAN / Wireless Channel (Wi-Fi)**:
  - **Wireless ADB (Android 11+)**: Supported via `GET /api/v1/adb/mdns` (`adb mdns services`), `POST /api/v1/adb/pair`, and `POST /api/v1/adb/connect`.
  - **Smart Hybrid Wireless Sync (Stage 1.6, mTLS + Scoped Wi-Fi ADB)**: When `POST /api/v1/adb/backup` runs on a wireless ADB serial (physical USB stays 100% wired) with `hybrid_mode: "auto"` (default; `"adb_only"` forces pure Wi-Fi ADB), `include_companion: true`, `remote_root: "/sdcard"`, paired LAN mTLS, and Companion installed, the server pre-creates a managed hybrid session (128-bit `hybrid_session_id`, exact hardware-serial layered baseline, `effectiveExcludes`) and launches `ACTION_HYBRID_SYNC` over ADB without `--ez auto_sync true`, server URLs, ports, or Bearer tokens. Companion responds strictly over authenticated LAN mTLS (`POST /api/v1/sessions/{id}/hybrid/ack` or `POST .../hybrid/decline` with `reason`; `12s` timeout falls back to full Wi-Fi ADB). Phase A streams personal data + non-sandbox `/sdcard` files (`FileBackupScanner.scanAll`) over pure mTLS (`mtlsOnly`, mDNS rediscovery, foreground `HybridSyncService`) and signals `POST .../hybrid/complete` (managed sessions reject `/commit`, isolate from `wireless_sync` SSE, and mirror `hybrid_handshake`/`hybrid_mtls`/`hybrid_adb_scoped` phases plus `transport_mode`/`fallback_reason` into `adb_backup` SSE; server cancel returns `409 session_canceled`). Phase B scans/pulls strictly `/sdcard/Android/data` and `/sdcard/Android/obb` via scoped Wi-Fi ADB, collects `installed_apps`, `device_info`, and post-Phase-A `homescreen_pages`, and commits one atomic snapshot (`Source: "adb"`, `Tags: ["hybrid-wireless"]`). Security & fallback invariants live in [SECURITY_BOUNDARIES.md](./SECURITY_BOUNDARIES.md) §3–§4.
  - **Companion HTTP Sync**: Connects to `http://<PC_LAN_IP>:<PORT>` (when the server is bound with `--addr 0.0.0.0:8765`).
  - **LAN mTLS (`--tls-addr 0.0.0.0:8766`)**:
    - Web UI calls `POST /api/v1/pair/start` to issue a 5-minute single-use pairing token and render `droidshadow://pair?url=<https-url>&fp=<ca-sha256-hex>&token=<token>`.
    - Companion scans the QR code, pins the CA SHA-256 fingerprint during TLS handshake, generates an ECDSA P-256 keypair, and calls `POST /api/v1/pair/exchange` with its SPKI public key to obtain a signed X.509 client certificate + CA PEM.
    - Subsequent LAN requests over `--tls-addr` authenticate directly via the verified, non-revoked mTLS client certificate (`tlsauth.IsCertAuthorized`) without requiring `--token`.
    - **mDNS Auto-Discovery (`_droidshadow._tcp.local.`)**: Server advertises its mTLS port with a `ca_fp=<ca-sha256-hex>` TXT record and refreshes server cert SANs on host LAN IP changes; Companion uses `NsdManager` (`LanDiscovery`) to match `ca_fp` and update its cached LAN `server_url`.
- **Bearer Token Auth**: Over plaintext HTTP with `--token <secret>`, all `/api/v1/*` endpoints (except `GET /api/v1/health`) require `Authorization: Bearer <secret>`.

---

## 3. Backup Session Lifecycle (`/api/v1/sessions/*`)

### Phase 1: Start Session (`POST /api/v1/sessions/start`)
- **Request** (`device_id` resolves via two-tier identity: PC-verified hardware serial when bound, else per-install `${manufacturer}-${model}-${6hex}`):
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
- **Response (`200 OK`)**: `{ "unchanged": [...], "need_upload": [...] }` — entries matching the baseline snapshot's `(size, mtime_ns)` are reused automatically (matching second-precision ADB `mtime_ns` against millisecond-precision Android `mtime_ns` when whole seconds match).

### Phase 3: Chunk Deduplication & Upload
1. **Check Existing Chunks (`POST /api/v1/chunks/exists`)**: Request `{ "hashes": ["<64-hex-blake3>", ...] }` -> Response `{ "missing": ["<64-hex-blake3>", ...] }`.
2. **Upload Missing Chunk (`PUT /api/v1/chunks/{hash}`)**: Raw chunk bytes (up to `chunker.max_size`); server verifies BLAKE3 hash, compresses with Zstd (if smaller), encrypts with AES-256-GCM, and seals into a pack.
3. **Register File Entries (`POST /api/v1/sessions/{id}/files`)**: Associates validated relative paths with ordered chunk hashes.

### Phase 4: Structured Datasets (`POST /api/v1/sessions/{id}/structured/{kind}`)
- Streams raw JSON payload (up to `128 MiB`) for a validated dataset `kind` (`^[a-zA-Z0-9._-]+$`), returning a `repo.BlobRef`.
- **Standard Dataset Kinds & JSON Schemas**:
  - `device_info`: `{ serial, manufacturer, model, market_name, android_version, sdk_int, fingerprint }`
  - `installed_apps`: `[{ package_name, version_code, installer, is_system }]`
  - `contacts`: `[{ id, display_name, phones, emails, organization, title, nickname, addresses, websites, events, note }]`
  - `sms`: `[{ id, thread_id, address, body, date_ms, type, read }]`
  - `call_logs`: `[{ id, number, cached_name, type, date_ms, duration_sec }]`
  - `calendar`: `[{ id, calendar_name, title, location, start_ms, end_ms, all_day, rrule }]`

### Phase 5: Commit Snapshot (`POST /api/v1/sessions/{id}/commit`)
- **Request**: `{ "tags": ["android-companion", "personal-data"] }`
- **Response (`200 OK`)**: Immutable `repo.Snapshot` with `id`, `stats` (`total_files`, `new_chunks`, `reused_chunks`, `dedup_saved_bytes`, `duration_ms`), `structured` blob refs, and optional interruption metadata (`incomplete`, `skipped_files`, `interrupt_reason`).
- **Inheritance & Baseline Layering**:
  - Non-interrupted wireless commits automatically inherit `Android/data/` and `Android/obb/` entries, prior personal `structured` datasets (`contacts`, `sms`, `call_logs`, `calendar`), `installed_apps`, and `homescreen_pages` from the latest complete baseline (with same-device history fallback for `installed_apps` and `homescreen_pages`).
  - `GetSnapshot("latest")` skips `incomplete: true` snapshots; ADB `resolveBaseline` enforces exact ID matching (`DeviceID`, `AltDeviceIDs`, `transportSerial`, `extractMDNSSerial`, zero fuzzy model fallback), layering the newest complete `adb` snapshot beneath a newer `protocol-v1` complete snapshot and overlaying newer `incomplete` snapshots oldest-to-newest.

---

## 4. Vault, ADB, Snapshot & System Endpoints

| Method & Path | Purpose & Key Contract Details |
| :--- | :--- |
| `GET /api/v1/health` | Server version, vault state, `can_shutdown`, snapshot/chunk counts (`Repo.SnapshotCount()`), cipher/chunker config |
| `GET /api/v1/events` | SSE stream for `adb_backup`, `restore_state`, `drill_state`, `adb_devices`, `adb_prefs`, `wireless_sync`, and `snapshot_committed` (see §5) |
| `GET /api/v1/vault/status` & `inspect` | Desktop vault state, recent vaults, path inspection |
| `POST /api/v1/vault/{init,unlock,lock}` | Initialize, unlock (`400` bad passphrase), or lock the encrypted vault (`423` on locked protected routes) |
| `DELETE /api/v1/vault/recent` | Remove a path from `recent_repos` without deleting disk files |
| `POST /api/v1/vault/gc` | Prune snapshots (`keep_last`) and compact unreferenced pack chunks (`dry_run` optional; `409` on active backup/restore) |
| `GET /api/v1/snapshots` & `/{id}` | List lightweight snapshot summaries (omitting `files` unless `?include_files=1`) or fetch full snapshot manifest by ID (supports `latest`) |
| `DELETE /api/v1/snapshots/{id}` | Delete a snapshot manifest by ID |
| `GET /api/v1/snapshots/{id}/file` | Decrypt & stream file (`?inline=1` sandboxed preview or `?download=1`) |
| `POST /api/v1/snapshots/{id}/zip` | Decrypt & stream full snapshot or selected paths/folders as an `application/zip` archive |
| `POST /api/v1/snapshots/{id}/restore` | Start async full or selective restore to a loopback local PC folder (`local`) or attached phone (`adb`, `/sdcard` confined, optional `write_nomedia` inside `/sdcard/DroidShadow_TestRestore/`), with size pre-filtered BLAKE3 deduplication, `skip`/`overwrite` conflict policy, and `409` backup/GC concurrency lock |
| `GET /api/v1/restore/status` & `POST .../cancel` | Poll or cancel active background restore job (also pushed over SSE `restore_state`) |
| `POST /api/v1/vault/verify` | Start async zero-disk vault-wide or single-snapshot (`snapshot_id`) cryptographic integrity verification |
| `POST /api/v1/snapshots/{id}/dry-run` | Start async zero-write restore drill: chunk/file BLAKE3 verification, streaming in-memory structured Markdown check, and optional read-only `local`/`adb` conflict & free-space diff |
| `GET /api/v1/drill/status`, `POST /api/v1/drill/{cancel,clear}` | Poll, cancel, or clear active verify/dry-run drill job and zero cached sanitized `DRILL_REPORT.md` (pushed over SSE `drill_state`) |
| `GET /api/v1/drill/preview/{kind}` | Loopback-only retrieval of cached sanitized `report` (`DRILL_REPORT.md`) or bounded ~30-record in-memory Markdown sample (`?snapshot_id=...&seed=...`) |
| `POST /api/v1/adb/cleanup-sandbox` | Loopback-only `rm -rf` strictly confined to child paths beneath `/sdcard/DroidShadow_TestRestore/` |
| `GET /api/v1/snapshots/{id}/structured/{kind}` | Decrypt & stream structured JSON dataset (optional `?filter_id=...` for short-lived selective restore filtering) |
| `GET /api/v1/snapshots/{id}/homescreen/{index}` | Decrypt & stream captured homescreen layout screenshot (`image/png`) by page index |
| `GET /api/v1/adb/devices` | List attached USB / Wireless ADB devices (USB first) with `transport`, model info, `host_os`, `host_arch`, `adb_path`, `default_excludes`, `companion_apk_available`, and `companion_apk_name` |
| `GET /api/v1/adb/device-identity` | Loopback/mTLS lookup (works while vault is locked) of uniquely attached ADB hardware serial & model deduplicated across transports: `200` (`{"hardware_device_id", "device_model"}`), `404` (`no_adb_device`), or `409` (`multiple_adb_devices`) |
| `GET /api/v1/adb/screen-state` | Check whether the target ADB device screen is unlocked (`{ serial, unlocked }`) prior to homescreen capture |
| `GET /api/v1/adb/mdns` | Discover LAN Wireless Debugging endpoints via `adb mdns services`, auto-recovering stale macOS mDNS caches and reporting host `adbkey.pub` rotation (`adb_key_changed`, `adb_key_fingerprint`) |
| `POST /api/v1/adb/{pair,connect,disconnect}` | Pair (`IP:Port` + code), connect, or disconnect Wireless ADB; `connect` failures return structured diagnostic codes (`pairing_required`, `port_refused`, `network_unreachable`) and `details` (`suggested_address`, `pairing_address`, `tcp_reachable`, `tls_cert_rejected`); successful `pair`/`connect` acknowledges current `adbkey.pub` |
| `POST /api/v1/adb/restart-server` | Restart local `adb` daemon (`kill-server` + `start-server`), clear stale Wi-Fi probe caches, and push refreshed `adb_devices` over SSE (`409` while backup/restore active) |
| `GET / PUT /api/v1/adb/excludes` | Read, persist (`data/excludes.json`), and sync unified Glob exclude rules (`{ serial, exists, excludes, updated_at, ok, pushed_to_device }`) over HTTP/mTLS |
| `GET / PUT /api/v1/adb/prefs` | Read, persist (`data/adb_prefs.json`), and sync ADB backup preferences (`{ serial, exists, capture_homescreen, updated_at, ok, pushed_to_device }`) via HTTP/mTLS, ADB `ACTION_SYNC_ADB_PREFS`, and `adb_prefs` SSE |
| `POST /api/v1/adb/install-companion` | Install bundled companion APK (preferring signed release over debug) or uploaded `multipart/form-data` `.apk`, set up `adb reverse`, and return resolved `hardware_device_id` / `device_model` |
| `POST /api/v1/adb/sync-companion` | Configure `adb reverse` (omitting `--ei server_port` if reverse fails) and launch Companion `ACTION_SYNC_NOW` (`--ez structured_only true` on post-ADB auto-sync, `--ez prefer_lan true` on wireless ADB, plus `--es hardware_device_id` & `--es hardware_device_model`) |
| `POST /api/v1/adb/restore-companion` | Configure `adb reverse` and launch Companion `ACTION_RESTORE_PERSONAL` with `snapshot_id`, `kinds` (`contacts`, `sms`, `call_logs`, `calendar`), optional per-dataset `record_ids` (registered as a short-lived `filter_id`), `--ez prefer_lan true` on wireless ADB, and hardware identity extras |
| `POST /api/v1/sessions/{id}/hybrid/{ack,decline,complete}` | Strictly mTLS-authenticated, cert-pinned handshake, fast fallback decline, and Phase A completion endpoints for PC-managed Stage 1.6 Smart Hybrid Wireless Sync sessions |
| `POST /api/v1/adb/backup`, `GET .../status`, `POST .../cancel` | Start, poll, or cancel async ADB incremental backup (`hybrid_mode: "auto" \| "adb_only"`, `transport_mode`/`fallback_reason`, syncing `excludes.json` and `adb_prefs.json` when omitted while honoring request overrides) |
| `POST /api/v1/pair/{start,exchange}`, `GET / DELETE /api/v1/pair/devices[/{id}]` | 5-minute single-use mTLS QR pairing, SPKI-to-X.509 cert issuance, paired device listing (with CA fingerprint & LAN IPs), and immediate cert revocation |
| `GET / PUT /api/v1/agent/policy`, `GET /api/v1/agent/config` | Loopback-only read/write of `data/agent_policy.json` (works while vault is locked) and discovery of stable `bin/droidshadow` symlink + MCP/CLI client snippets |
| `POST / DELETE /mcp` | Loopback-only MCP Streamable HTTP JSON-RPC 2.0 endpoint (loopback `RemoteAddr`, `Host`, and `Origin` guards + optional Bearer token) |
| `POST /api/v1/system/shutdown` | Opt-in graceful server shutdown (`desktop` / `serve --allow-shutdown`; `403` disabled, `409` active backup) |

---

## 5. Real-Time SSE Progress & Session Lifecycle (`GET /api/v1/events`)

`GET /api/v1/events` streams live `adb_backup`, `restore_state`, `drill_state`, `adb_devices`, `adb_prefs`, `wireless_sync`, and `snapshot_committed` events.
- **`wireless_sync` Event Schema**: Emitted when a companion / `protocol-v1` backup session starts, diffs a manifest, uploads chunks/files/structured datasets, commits, or times out into `"interrupted"` (`5m` inactivity watchdog persists an `incomplete: true` partial snapshot via `CommitIncomplete`; `SessionManager` evicts stale sessions after `30m` uncommitted / `10m` committed TTL):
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
- `state`: `"idle" | "syncing" | "committed" | "interrupted"`. `phase`: `"start" | "manifest" | "chunks" | "files" | "structured" | "committed"`.
- Phase transitions, file completion, structured uploads, and commits emit immediately; repeated chunk/file uploads are throttled to `250ms`. Late-joining SSE clients immediately receive the active `wireless_sync` payload if `"syncing"`.

---

## 6. Local AI Agent Protocol (`droidshadow mcp` & Daemon CLI)

- **Auto-Discovery (`runtime.json` & Stable Symlink)**: `droidshadow desktop` and `droidshadow serve` atomically write `os.UserConfigDir()/DroidShadow/runtime.json` (`{ "url", "pid", "started_at" }`, mode `0600`, zero secrets) and—when AI Agent access is enabled—refresh `os.UserConfigDir()/DroidShadow/bin/droidshadow` (skipping ephemeral `go run` / `go test` paths, and removing the symlink + empty `bin/` dir whenever AI Agent access is disabled). `droidshadow mcp`, `droidshadow status`, `droidshadow devices`, and `droidshadow snapshots` (when `--repo` is omitted) resolve the active daemon via `--server` -> `DROIDSHADOW_SERVER` -> `runtime.json` -> `127.0.0.1:8765`.
- **MCP Transports (Streamable HTTP `POST /mcp` & Stdio `droidshadow mcp`)**: Share one JSON-RPC 2.0 handler (`2025-03-26` / `2024-11-05`), 4 resources (`droidshadow://status`, `droidshadow://devices`, `droidshadow://policy`, `droidshadow://drill-report`), and 12 semantic tools (policy enforcement & security guardrails in [SECURITY_BOUNDARIES.md](./SECURITY_BOUNDARIES.md) §3):
  - **L0 Read-Only**: `droidshadow_status` (compacted backup summary), `droidshadow_devices` (USB/Wi-Fi ADB, optional mDNS, and `paired_mtls`), `droidshadow_snapshots`, `droidshadow_search_files`, `droidshadow_verify` (`verify`/`dry_run`/`status`; `cancel` requires L1), `droidshadow_gc_preview` (strictly `dry_run: true`).
  - **L1 Safe Operations** (`policy.allow_operations`): `droidshadow_backup` (optional `hybrid_mode`, strips raw `snapshot.files` to `files_count`, maps `structured` to `structured_kinds`, caps `warnings` to 20), `droidshadow_sync_companion`, `droidshadow_wifi_adb`, `droidshadow_excludes`, `droidshadow_export` (`local` with `skip` conflict policy or `sandbox` under `/sdcard/DroidShadow_TestRestore/<sanitized-short-id>`), plus `droidshadow_verify` `cancel`.
  - **L2 Opt-In Sensitive** (`policy.allow_sensitive_read` + `policy.sensitive_kinds`): `droidshadow_query_personal_data` (max 50 records, unconditional SMS OTP masking).
  - **L3 Human-Only**: Vault unlock, snapshot deletion, destructive GC, live `/sdcard` overwrite, and mTLS device revocation are never exposed.

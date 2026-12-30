# Key Decisions: Transport Layer and USB ADB Pull Bridge

## Decision 1: Zero-Temp-Disk Streaming via `adb exec-out cat`
- **Status**: Accepted
- **Context**: Pulling tens or hundreds of gigabytes from `/sdcard` via `adb pull` to a staging directory before chunking doubles local disk usage and causes severe I/O amplification on the host SSD.
- **Decision Outcome**:
  - Enumerate files in a single `adb shell find <root>/. -type f -exec stat -c '%s %Y %a %n' {} +` call.
  - Skip unchanged files against the previous `adb` snapshot for the same `device_id` using `(Size, MtimeNs)`.
  - Stream only new or modified files via a bounded worker pool (`1–16` goroutines, default `4`) using `adb exec-out cat -- '<remote_path>'` piped directly into `Repo.PutStream`, bypassing host staging directories and avoiding CRLF mangling on binary media.
- **Alternatives Considered & Why Rejected**:
  - *`adb pull` into a temporary directory*: Wastes host disk space and prevents immediate FastCDC chunking as bytes arrive over USB.
  - *`adb shell cat`*: PTY line-ending translation corrupts binary files (`\n` -> `\r\n`) on older Android/ADB builds; `exec-out` provides a clean raw byte stream.
- **Consequences**: Zero intermediate disk footprint on the PC, deterministic incremental skips, and full preservation of spaces, quotes, and Unicode filenames via POSIX single-quote escaping (`ShellQuote`).

## Decision 2: Symlink-Safe `/sdcard/.` Scan, EOF Sentinel & Partial-Error Tolerance
- **Status**: Accepted (updated 2026-12-30 with EOF completion sentinel)
- **Context**: On modern Android (including ColorOS / Oppo Find X6 Pro), `/sdcard` is a symlink to `/storage/emulated/0`, so `find /sdcard` without `/.` returns zero entries, while `find -L` risks infinite loops or crossing into unwanted symlinks. Scoped folders such as `Android/data` legitimately return `Permission denied` (exit status 1) for the `shell` UID on non-rooted devices, but tolerating any non-zero exit whenever stdout was non-empty previously allowed a mid-stream wireless ADB disconnect during `find | xargs stat` to commit a truncated snapshot as complete (causing thousands of unchanged files to re-transfer on the next run).
- **Decision Outcome**:
  - Scan `<cleanRoot>/.` with batched `xargs -0 -n 100 stat -c '%s %Y %a %n'` followed by `; rc=$?; printf '__DS_SCAN_EOF__:%d\n' "$rc"; exit "$rc"` so `find` dereferences only the top-level `/sdcard` entry point and emits an explicit completion marker only when the pipeline finishes cleanly.
  - Require the trailing `__DS_SCAN_EOF__:<rc>` marker on stdout, reject fatal ADB disconnect errors even when stdout is non-empty, and reject signal termination (`rc >= 128`) with wrapped `io.ErrUnexpectedEOF` so `scanRemoteFilesWithRetry` retries/reconnects rather than committing a truncated file list.
  - When the completion marker is present with benign partial exit codes (`0`, `1`, `123`), preserve stderr `Permission denied` lines as non-fatal warnings and continue processing discovered entries; surface unexpected non-zero exit codes as explicit warnings even when stderr already contains permission lines.
  - Provide `SkipErrors` (default enabled in `backup-adb`, disabled with `--strict`) to tolerate files that vanish mid-backup (e.g., transient app caches).
- **Consequences**: Reliable scans on non-rooted ColorOS/Android devices that tolerate restricted subdirectories while failing closed against silent wireless scan truncation.

## Decision 3: Installed App Inventory via `pm list packages` with Legacy Fallback
- **Status**: Accepted
- **Context**: The project requirement explicitly captures installed package metadata without redundantly backing up APK binaries, while Android OS versions differ in `pm list packages --show-versioncode` support.
- **Decision Outcome**:
  - Query `pm list packages -i --show-versioncode` (with `-3` by default, or all packages when `--all-apps` is set), automatically falling back to `pm list packages -i` if the option is rejected.
  - Store `device_info` and `installed_apps` as deduplicated, encrypted JSON structured blobs (`Snapshot.Structured`) retrievable via `droidshadow export-structured`.
- **Consequences**: Clean, human-readable JSON inventory stored inside the exact same encrypted snapshot timeline as `/sdcard` files.

## Decision 4: Framed `exec-out` Streaming, Wireless ADB Resilience, Layered Baselines, and Clean SSE Shutdown
- **Status**: Accepted (supersedes raw `adb exec-out cat` in Decision 1)
- **Context**: Raw `adb exec-out cat` mixes stderr text into stdout on per-file open failures (e.g., `Android/data` WAL/SHM permission denials), risking corrupt chunks or false fatal disconnect aborts. Over Wi-Fi ADB, 4 concurrent streams saturate OEM wireless stacks and cause half-open socket hangs; meanwhile, `protocol-v1` wireless snapshots could shadow earlier `adb` baselines for `Android/data`/`Android/obb`, and open SSE streams stalled `http.Server.Shutdown` for 10 seconds.
- **Decision Outcome**:
  - Wrap `OpenRemoteFile` in a subshell-guarded `sh -c` header check (`( : <"$1" ) 2>&1`) emitting `__DS_OK__\n` or `__DS_ERR__:<msg>\n` before `cat`, paired with `idleTimeoutReader` (`30s` wireless / `60s` USB) and device-side `find ... -prune` exclude compilation.
  - Default wireless ADB backups to `Concurrency=1`, `MaxRetries=3`, and exponential backoff (`2s`) with `ProbeDevice`/`Connect`/`DiscoverMDNS` reconnect recovery.
  - Layer `resolveBaseline` (`adb` base -> newer `protocol-v1` -> `incomplete`) using strict exact ID matching (model-based fuzzy matching was subsequently removed in Decision 5).
  - Expose idempotent `Server.CloseSSE()` and call it before `tlsSrv.Shutdown` / `httpSrv.Shutdown`.
- **Alternatives Considered & Why Rejected**:
  - *Keep raw `adb exec-out cat` and inspect exit status after `PutStream`*: Leaves orphan error-text chunks in the pack repository and cannot distinguish 0-byte files from open failures.
  - *Keep `Concurrency=4` on Wi-Fi ADB*: Frequently stalls ColorOS/Android wireless ADB daemons mid-transfer.
- **Consequences**: Zero corrupt error chunks, prompt recovery from half-open wireless sockets, preserved `Android/data` baselines across transport switches, and instant server shutdown.

## Decision 5: PC-Verified Hardware `device_id` Binding & Removal of Fuzzy Model Baseline Matching
- **Status**: Accepted (supersedes `displayModel` / `ro.product.model` fuzzy baseline matching in Decision 4)
- **Context**: Non-root Android apps cannot read `ro.serialno` / `Build.getSerial()`, so the Companion app previously sent a bare `${manufacturer}-${model}` slug (or `MTLSStore.deviceId`) as `device_id`, while PC ADB backups used the hardware serial. Relying on `sameDeviceModel` fuzzy fallback in `resolveBaseline` risked cross-contaminating baselines and inherited personal datasets (`contacts`, `sms`, `call_logs`, `calendar`) whenever two phones of the same model shared a single encrypted vault.
- **Decision Outcome**:
  - **PC-Side Verification Channels (`server/internal/adb/`, `server/internal/api/`)**:
    - Expose `GET /api/v1/adb/device-identity` gated by `isLoopbackOrMTLS(r)` (working over loopback or authenticated mTLS even when the vault is locked), probing online ADB devices, deduplicating USB/Wi-Fi/mDNS transports by hardware serial, and returning `200 OK` (`{"hardware_device_id", "device_model"}`), `404` (`no_adb_device`), or `409` (`multiple_adb_devices`).
    - Pass validated, shell-quoted `--es hardware_device_id` and `--es hardware_device_model` Intent extras on every Companion `am start` call (`ACTION_SYNC_NOW`, `ACTION_RESTORE_PERSONAL`), and include `hardware_device_id` / `device_model` in `POST /api/v1/adb/install-companion` responses.
    - Remove `sameDeviceModel` and fuzzy model fallback from `server/internal/adb/backup.go` (`resolveBaseline`), keeping only strict exact ID matching (`DeviceID`, `AltDeviceIDs`, `transportSerial`, `extractMDNSSerial`).
  - **Android `DeviceIdentityStore` & Explicit Confirmation (`android/`)**:
    - Persist `hardware_device_id`, `hardware_synced_at`, `hardware_device_model`, and a lazily generated 6-char hex `fallback_suffix` (`SecureRandom`) in dedicated `SharedPreferences("droidshadow_identity", MODE_PRIVATE)` (`allowBackup="false"`).
    - Enforce strict two-tier `resolveEffectiveDeviceId(manufacturer, model)` across all pairing, manual sync, background sync, and PC ADB trigger call sites with **no legacy `MTLSStore.deviceId` fallback**: bound `hardware_device_id` first, else `"${slug(manufacturer)}-${slug(model)}-${fallbackSuffix}"`.
    - Gate every incoming hardware ID binding (from ADB Intent or Settings **Sync Hardware ID from PC**) behind a user confirmation `AlertDialog` (initial bind confirmation, silent ignore on identical ID, mismatch warning with Replace / Keep Current choices).
  - **Multi-Device Timeline Visibility (`web/`)**: Display a subtle device identity row (`device_model`, compact monospace `device_id` pill, and full tooltip) on every snapshot card in `SnapshotTimeline.tsx`.
- **Alternatives Considered & Why Rejected**:
  - *Keep `sameDeviceModel` fuzzy fallback*: Unsafe for multi-device vaults containing two identical phone models.
  - *Silently auto-bind hardware IDs without confirmation*: If another phone is temporarily plugged into the PC during manual sync, silent binding could misattribute the app to the wrong hardware serial.
  - *Fall back to legacy `MTLSStore.deviceId` or `ANDROID_ID`*: Re-introduces model-only collisions for previously paired installs and diverges from PC ADB hardware serials.
- **Consequences**: Zero baseline cross-contamination between same-model devices, unified wireless + ADB snapshot histories after a single confirmed PC sync, and clear multi-device attribution in both Settings and the Web UI snapshot timeline.

## Decision 6: Wireless ADB `adb pull` Transport, Direct `host:port` Preference, Force-Disconnect Recovery & Retry Telemetry
- **Status**: Accepted (refines wireless ADB path from Decision 4 while preserving zero-temp-disk `exec-out` for USB)
- **Context**: Real-world wireless ADB (`_adb-tls-connect._tcp`) sessions on ColorOS (`PGEM10`) exhibited three failure modes despite healthy LAN Wi-Fi (0% packet loss): (1) large stdout transfers via `adb exec-out` (`screencap -p`, large `.apk` streams) and unfiltered `dumpsys` calls stalled over ADB TLS pipes; (2) preferring `_adb-tls-connect._tcp` bound backups to a churning mDNS auto-connector handle (`transport_id` > 1000) even when a responsive `host:port` connection existed; and (3) `adb connect` on a half-open `host:port` TCP socket returned `"already connected"` as a no-op without tearing down the dead transport, while silent backoff sleeps made the Web UI appear frozen.
- **Decision Outcome**:
  - **Wireless `adb pull` & On-Device Filtering**: Route wireless file transfers (`PullRemoteFileWithTimeout`) and wireless homescreen captures (`captureScreenshotViaPull`) through `adb pull` (ADB sync protocol) with per-file temp-directory cleanup and `os.Stat` size-growth idle watchdog (`30s`), keeping zero-temp-disk framed `exec-out` for USB. Filter `IsScreenUnlocked` `dumpsys power`/`window policy` on-device via `grep -iE` with `12s`/`20s` per-command timeouts, per-page retries, and partial-page preservation.
  - **Direct `host:port` Preference & Force-Disconnect Reconnect**: Prefer responsive `host:port` serials over `_adb-tls-connect._tcp` in `resolveAutoBackupSerial` and `ensureWirelessTransportReady`; recognize `exit status 255` as a disconnect; bound each reconnect op (`Disconnect`/`Connect`/`ProbeDevice`/`DiscoverMDNS`/`ListDevices`) to `5s`; force `adb disconnect` before reconnecting stale `host:port` sockets; fall through to `DiscoverMDNS` on port rotation and online `ListDevices` mDNS as a final fallback.
  - **Live Retry UI Telemetry**: Propagate `RetryState` (`attempt`, `max_attempts`, `next_retry_at`, `probing`, `stage`) over `adb_backup` SSE events so `VaultStage.tsx` renders an inline amber reconnect banner with client-side countdown and elapsed probing timers while keeping active progress visible.
  - **Wireless Companion Transport Preference & Bidirectional `adb reverse` Reconnect (`2026-12-30`)**: On wireless ADB serials, the server probes the transport before setting up `adb reverse` (invoking `EnsureWirelessTransportReady` only if the probe fails), emits `--ez prefer_lan true` and omits `--ei server_port` whenever `adb reverse` fails, and runs a bounded `3m` `adb reverse` auto-heal watchdog (`5s` tick / `10s` stall threshold, canceled on new commit, competing backup/restore/drill jobs, vault lock, ADB restart, or `Server.Close`) so unpaired wireless devices recover automatically from mid-upload tunnel drops. On Android, `DroidShadowClient` sets `Connection: close` on loopback (`127.0.0.1`/`localhost`) requests to avoid stale Keep-Alive reuse and omits `Authorization: Bearer` on mTLS `https://` requests; `TransportRouter` orders locally pinned LAN mTLS (`:8766`) ahead of loopback when `prefer_lan=true` (and vice versa on USB), fails over across transports with mDNS rediscovery, performs bounded exponential backoff retries (`2s -> 4s -> 8s`, surfacing 8-locale `sync_progress_reconnecting` progress), and recovers `409 Conflict` on retried `commitSession` strictly by matching `snap.device_id == devId`.
- **Alternatives Considered & Why Rejected**:
  - *Keep `adb exec-out` for wireless ADB*: Repeatedly stalls on ColorOS/Android wireless TLS streams for screenshots and multi-MB files.
  - *Call `adb disconnect` on `_adb-tls-connect._tcp`*: The `adb` mDNS daemon immediately auto-reconnects it, increasing transport churn.
  - *Use a fixed wall-clock timeout on `adb pull`*: Would prematurely abort legitimate multi-gigabyte video pulls over Wi-Fi; polling local file size growth avoids false timeouts while catching true stalls.
- **Consequences**: Wireless ADB backups tolerate large files, half-open TCP drops, and dynamic port rotations with transparent UI feedback, at the trade-off of transient local temp space equal to the single file currently being pulled (`concurrency=1`).

## Decision 7: Actionable Wi-Fi ADB Connect Diagnostics & Host `adbkey.pub` Rotation Detection
- **Status**: Accepted (`2026-12-28`, `v0.3.1`)
- **Context**: Android 11+ Wireless Debugging rejects unrecognized client TLS certificates silently during post-handshake SSL verification (`SSLV3_ALERT_CERTIFICATE_UNKNOWN`), while `adb connect <ip:port>` surfaces only a generic `failed to connect to <ip:port>`. Similarly, when Wireless Debugging is toggled off or its randomized port changes, users lacked clear distinction between pairing/certificate rejection, closed/rotated ports, and network reachability errors.
- **Decision Outcome**:
  - **Server-Side Failure Classification (`server/internal/api/adb_wifi_diag.go`)**: On `POST /api/v1/adb/connect` failure, run a bounded `1.5s` TCP dial probe plus a bounded 32 KiB tail check of the local ADB daemon log (`adb.<uid>.log`) for recent `SSLV3_ALERT_CERTIFICATE_UNKNOWN` entries matching the target address, classifying failures into `pairing_required`, `port_refused`, or `network_unreachable` and attaching mDNS-discovered `pairing_address` or `suggested_address` in `details` (also forwarded through MCP `DaemonClient` error responses).
  - **Proactive Host Key Rotation Tracking**: Persist only the SHA-256 fingerprint of the host's public `adbkey.pub` (never private `adbkey`) in `data/adb_wifi_state.json`. Record the first observed key quietly without alarming; report `adb_key_changed: true` in `GET /api/v1/adb/mdns` when the host key rotates until cleared by a successful wireless `pair` or `connect`.
  - **Guided Recovery UX (`web/src/components/SetupGuideModal.tsx`)**: Render structured diagnostic cards across all 8 locales with one-click **Go Re-pair** + automatic post-pair reconnect, one-click switch to discovered mDNS ports, concise 3-step phone port-finding guidance, and collapsible raw CLI details.
- **Consequences**: Eliminates false network troubleshooting when `~/.android/adbkey` regenerates or phone authorizations expire, and turns opaque CLI failures into one-click recovery flows in both Web UI and MCP agents.

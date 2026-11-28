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

## Decision 2: Symlink-Safe `/sdcard/.` Scan & Partial-Error Tolerance
- **Status**: Accepted
- **Context**: On modern Android (including ColorOS / Oppo Find X6 Pro), `/sdcard` is a symlink to `/storage/emulated/0`, so `find /sdcard` without `/.` returns zero entries, while `find -L` risks infinite loops or crossing into unwanted symlinks. Additionally, scoped folders such as `Android/data` return `Permission denied` (exit status 1) for the `shell` UID on non-rooted devices.
- **Decision Outcome**:
  - Scan `<cleanRoot>/.` so `find` dereferences only the top-level `/sdcard` entry point without following nested symlinks.
  - When `find` produces stdout alongside a non-zero exit code, record stderr lines as non-fatal warnings and continue processing discovered entries.
  - Provide `SkipErrors` (default enabled in `backup-adb`, disabled with `--strict`) to tolerate files that vanish mid-backup (e.g., transient app caches).
- **Consequences**: Reliable scans on non-rooted ColorOS/Android devices without aborting an entire backup over protected or transient subdirectories.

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

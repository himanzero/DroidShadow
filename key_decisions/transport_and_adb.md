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
  - Store `device_info` and `installed_apps` as deduplicated, encrypted JSON structured blobs (`Snapshot.Structured`) retrievable via `driodshadow export-structured`.
- **Consequences**: Clean, human-readable JSON inventory stored inside the exact same encrypted snapshot timeline as `/sdcard` files.

## Decision 4: Framed `exec-out` Streaming, Wireless ADB Resilience, Layered Baselines, and Clean SSE Shutdown
- **Status**: Accepted (supersedes raw `adb exec-out cat` in Decision 1)
- **Context**: Raw `adb exec-out cat` mixes stderr text into stdout on per-file open failures (e.g., `Android/data` WAL/SHM permission denials), risking corrupt chunks or false fatal disconnect aborts. Over Wi-Fi ADB, 4 concurrent streams saturate OEM wireless stacks and cause half-open socket hangs; meanwhile, `protocol-v1` wireless snapshots could shadow earlier `adb` baselines for `Android/data`/`Android/obb`, and open SSE streams stalled `http.Server.Shutdown` for 10 seconds.
- **Decision Outcome**:
  - Wrap `OpenRemoteFile` in a subshell-guarded `sh -c` header check (`( : <"$1" ) 2>&1`) emitting `__DS_OK__\n` or `__DS_ERR__:<msg>\n` before `cat`, paired with `idleTimeoutReader` (`30s` wireless / `60s` USB) and device-side `find ... -prune` exclude compilation.
  - Default wireless ADB backups to `Concurrency=1`, `MaxRetries=3`, and exponential backoff (`2s`) with `ProbeDevice`/`Connect`/`DiscoverMDNS` reconnect recovery.
  - Layer `resolveBaseline` (`adb` base -> newer `protocol-v1` -> `incomplete`) and match both `displayModel` and raw `ro.product.model`.
  - Expose idempotent `Server.CloseSSE()` and call it before `tlsSrv.Shutdown` / `httpSrv.Shutdown`.
- **Alternatives Considered & Why Rejected**:
  - *Keep raw `adb exec-out cat` and inspect exit status after `PutStream`*: Leaves orphan error-text chunks in the pack repository and cannot distinguish 0-byte files from open failures.
  - *Keep `Concurrency=4` on Wi-Fi ADB*: Frequently stalls ColorOS/Android wireless ADB daemons mid-transfer.
- **Consequences**: Zero corrupt error chunks, prompt recovery from half-open wireless sockets, preserved `Android/data` baselines across transport switches, and instant server shutdown.

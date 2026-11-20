# Dev Log: USB ADB Wired Incremental Pull Tool (`internal/adb` & CLI)

- **Timestamp**: 2026-11-20T23:24:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Before completing the Android companion app and embedded Web UI, users need an immediate way to back up an unrooted Android device (such as the Oppo Find X6 Pro) over USB ADB into DriodShadow's encrypted FastCDC repository with incremental skip support and app inventory capture.

## Technical Decisions Made
- **ADB Client & Scanner (`server/internal/adb/client.go`)**:
  - Added `Runner` abstraction + `ExecRunner` for testable ADB process execution (`Run` and `Stream`).
  - Implemented `ListDevices`, `ResolveDevice` (with clear `unauthorized` and multi-device `--serial` guidance), `GetDeviceInfo` (single `getprop` batch preferring ColorOS `ro.vendor.oplus.market.name`), `ListInstalledApps` (`pm list packages -i --show-versioncode` with legacy fallback), `ScanRemoteFiles` (`/sdcard/.` traversal, space/Unicode-safe `parseStatLine`, exclude filters, and partial scan warning tolerance), `OpenRemoteFile` (`exec-out cat`), and `ReversePort` / `ForwardPort`.
- **Streaming Backup Orchestrator (`server/internal/adb/backup.go`)**:
  - Implemented `BackupDevice` with baseline resolution (`DeviceID` + `Source == "adb"`), `(Size, MtimeNs)` unchanged-file skipping, bounded worker-pool streaming (`Concurrency` `1..16`, default `4`) directly into `Repo.PutStream`, `SkipErrors` vanished-file tolerance, and structured JSON snapshots (`device_info`, `installed_apps`).
- **CLI Subcommands (`server/cmd/driodshadow/main.go`)**:
  - Added `devices`, `backup-adb`, and `export-structured` while keeping all existing commands (`init`, `backup-dir`, `snapshots`, `restore`, `serve`) intact.

## Files Created or Modified
- `server/internal/adb/client.go` (Created)
- `server/internal/adb/backup.go` (Created)
- `server/internal/adb/adb_test.go` (Created)
- `server/cmd/driodshadow/main.go` (Modified)
- `key_decisions/transport_and_adb.md` (Created)
- `dev_logs/2026-11-20_usb_adb_pull_backup.md` (Created)
- `README.md` (Modified - added USB ADB CLI quick-start section in Simplified Chinese)

## Verification & Testing Results
- `go vet ./...`: Passed with zero warnings.
- `go test -count=1 -race -v ./...`: All tests passed across `internal/adb` (5 tests including concurrent full/incremental/error-skipping `BackupDevice` under `-race`), `internal/api`, `internal/chunker`, `internal/crypto`, and `internal/repo`.
- End-to-end CLI smoke test with an executable fake `adb` script over a symlinked `/sdcard` directory: Verified `devices`, `init`, full `backup-adb`, incremental `backup-adb` (`unchanged_files=2`, `uploaded_bytes=0`, `dedup_saved_bytes=489`), `export-structured --kind installed_apps`, and `restore` + `diff -r` byte-for-byte parity. Temporary smoke workspace and `/tmp/driodshadow_test_bin` were removed afterward.

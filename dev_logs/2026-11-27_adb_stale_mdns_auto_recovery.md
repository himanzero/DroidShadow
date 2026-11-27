# Dev Log: Automatic Stale ADB mDNS Detection & Recovery

- **Timestamp**: 2026-11-27T23:53:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Long-running `adb` background daemons on macOS can occasionally stall their internal mDNS watcher, causing `adb mdns services` to return an empty list even while Android Wireless Debugging (`_adb-tls-connect._tcp` / `_adb-tls-pairing._tcp`) is actively broadcasting on the local network (verified via macOS `dns-sd -B`).

## Technical Decisions Made
- **Added `Client.RestartServer(ctx)` (`server/internal/adb/client.go`)**:
  - Executes `adb kill-server` followed by `adb start-server`.
- **Automatic Stale mDNS Detection & Recovery (`server/internal/api/adb_handlers.go`, `server/internal/api/server.go`)**:
  - In `GET /api/v1/adb/mdns`, when `adb mdns services` yields zero reachable services, `maybeRecoverStaleADBMDNS` checks:
    1. No USB/Wi-Fi backup is currently running (`adbState.State != "running"`).
    2. Cooldown (`30s`) since the last auto-restart has elapsed (`adbRestartMu` / `lastADBMdnsRestart`).
    3. No ADB device is currently attached (`client.ListDevices(ctx)` is empty) so active connections are never disrupted.
    4. System mDNS (`hasDarwinSystemADBMdns` via `/usr/bin/dns-sd -B` with a `700ms` timeout on macOS) actually detects an active `_adb-tls-connect._tcp` or `_adb-tls-pairing._tcp` advertisement.
  - Only when all four guards pass does the server restart `adb`, wait `500ms` for its mDNS cache to populate, and re-run `DiscoverMDNS`, returning `"restarted_adb": true` in the response.

## Files Created or Modified
- `server/internal/adb/client.go` (Modified — added `RestartServer`)
- `server/internal/api/server.go` (Modified — added `mdnsSystemProbe`, `adbRestartMu`, `lastADBMdnsRestart`)
- `server/internal/api/adb_handlers.go` (Modified — added `maybeRecoverStaleADBMDNS` and `hasDarwinSystemADBMdns`)
- `server/internal/api/adb_wifi_test.go` (Modified — added `TestADBMDNSAutoRecovery`)
- `dev_logs/2026-11-27_adb_stale_mdns_auto_recovery.md` (Created)

## Verification & Testing Results
- `go vet ./...` and `go test -count=1 -race ./internal/adb ./internal/api`: Passed (`internal/adb` 6.216s, `internal/api` 7.669s, including `TestADBMDNSAutoRecovery`).
- `./scripts/build_macos_app.sh --skip-web` & `codesign --verify --deep --strict ./build/DriodShadow.app`: Passed.

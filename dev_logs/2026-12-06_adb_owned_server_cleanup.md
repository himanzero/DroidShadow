# Dev Log: Owned ADB Server Cleanup on Server Exit

**Date**: 2026-12-06  
**Author / Agent**: Antigravity  

## 1. Context & Motivation
Previously, when the DroidShadow PC server (`droidshadow serve` or the macOS menu bar app) exited, it stopped only the HTTP/mTLS servers and active background jobs without cleaning up the local `adb` daemon. When DroidShadow launched an `adb` server itself (especially using a bundled `adb` binary inside the `.app` bundle), leaving the daemon running in the background could cause version mismatch warnings with system `adb` tools or leave an unneeded background process alive for non-developer users. However, unconditionally running `adb kill-server` on exit would disrupt external tools (e.g., Android Studio, `scrcpy`, terminal sessions) that were already using a shared `adb` daemon before DroidShadow started.

## 2. Technical Decisions Made
- **Ownership Tracking via Pre-Invocation TCP Port Probe (`server/internal/adb/client.go`)**:
  - Before `ExecRunner` executes its first server-interacting `adb` command (excluding `version`, `help`, and `kill-server`), it probes `127.0.0.1:<port>` (respecting `ANDROID_ADB_SERVER_PORT`, defaulting to `5037`) via a short TCP dial (`150ms` timeout).
  - If the port is already listening, `serverPreexisting` is recorded as `true` and DroidShadow will never stop the daemon on exit.
  - If the port is not listening and a server-interacting command is invoked (`serverUsed = true`), `KillOwnedServer(ctx)` checks whether the port is currently listening and executes `adb kill-server`.
  - Exposed an optional `OwnedServerKiller` interface on `adb.Client.KillOwnedServer(ctx)` so test mock runners do not touch the host's real ADB daemon unless explicitly implementing the interface.
- **Cached Client & Shutdown Hook (`server/internal/api/adb_handlers.go`, `server/internal/api/server.go`)**:
  - Cached the resolved default `*adb.Client` in `Server.resolvedADBClient` (guarded by `resolvedADBMu`) so ownership state persists across requests and SSE polls.
  - Called `adbClient.KillOwnedServer` with a `2s` timeout in `Server.Close()` after all `adbWG`, `restoreWG`, and `drillWG` workers have drained, fitting safely inside the macOS menu bar app's `3.0s` graceful termination window.

## 3. Files Created or Modified
- `server/internal/adb/client.go`: Added `ExecRunner` pre-invocation port probing (`noteBeforeExec`, `isPortListening`, `adbServerAddress`, `isServerCommand`), `ExecRunner.KillOwnedServer`, `OwnedServerKiller`, and `Client.KillOwnedServer`.
- `server/internal/api/adb_handlers.go`: Cached resolved `*adb.Client` in `resolveADBClient()` and added `currentADBClient()`.
- `server/internal/api/server.go`: Added `resolvedADBMu`/`resolvedADBClient` fields and invoked `KillOwnedServer` during `Server.Close()`.
- `server/internal/adb/adb_test.go`: Added `TestExecRunnerKillOwnedServer` covering pre-existing servers, `version`-only commands, owned daemon cleanup, already-stopped daemons, and `ANDROID_ADB_SERVER_PORT` resolution.
- `server/internal/api/adb_wifi_test.go`: Added `TestServerCloseKillsOwnedADBServer` verifying `Server.Close()` calls `KillOwnedServer`.
- `dev_logs/2026-12-06_adb_owned_server_cleanup.md`: Added this engineering log.
- `android/app/build.gradle.kts`, `android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt`, `scripts/build_macos_app.sh`, `server/internal/api/server.go`, `web/src/App.tsx`, `server/internal/webui/dist/`: Bumped build number to `0.1.2 (005)` (Android `versionCode` `7`, macOS `CFBundleVersion` `005`) and rebuilt embedded Web UI assets.

## 4. Verification & Testing Results
- Ran `cd web && npm run build` (`tsc --noEmit && vite build`): succeeded (`server/internal/webui/dist/` updated).
- Ran `cd server && go test -race -count=1 ./internal/adb/... ./internal/api/... ./internal/webui/...`:
  - `ok droidshadow/server/internal/adb (12.171s)`
  - `ok droidshadow/server/internal/api (6.932s)`
  - `ok droidshadow/server/internal/webui (4.115s)`

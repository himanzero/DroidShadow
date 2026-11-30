# Backup Reconnect & Retry Countdown Telemetry UI

- **Timestamp**: 2026-12-01 00:50 +08:00
- **Author / Agent**: Antigravity

## Context & Motivation
While ADB backup now recovers automatically from transient wireless disconnects across homescreen capture, `/sdcard` scanning, and file streaming, the Web UI previously froze on the last progress percentage/text during exponential backoff waits (`2s / 4s / 8s`) and mDNS probe reconnects, making it look hung to users.

## Technical Decisions Made
- **Backend retry telemetry (`server/internal/adb/backup.go`, `homescreen.go`, `server/internal/api/adb_handlers.go`)**:
  - Added `RetryState` (`attempt`, `max_attempts`, `next_retry_at`, `probing`, `stage`) to `adb.ProgressEvent` and `ADBBackupState`.
  - Emitted retry state transitions (backoff countdown timestamp and probing state) from `CaptureHomescreenWithRetry`, `scanRemoteFilesWithRetry`, and `streamRemoteFileWithRetry`.
  - Cleared `ADBBackupState.Retry` automatically whenever a subsequent normal `ProgressEvent` arrives or when the job finishes.
- **Web UI live reconnect feedback (`web/src/components/VaultStage.tsx`, `web/src/styles/editorial.css`, `web/src/lib/api.ts`)**:
  - Preserved the active phase text and progress bar percentage during retries instead of overwriting progress.
  - Switched the stage status chip to `warning` (`Reconnecting (attempt/max)`) and applied an amber pulsing style to the progress bar while retrying (respecting `prefers-reduced-motion`).
  - Added an inline amber `.vault-retry-banner` below the progress bar showing the attempt/max count and a client-side 1s countdown computed from `next_retry_at` (or `"Probing device…"` transitioning to `"Probing device · Xs"` once probing starts), avoiding extra per-second SSE traffic.
  - Added a subtle 2.2s `.vault-reconnected-toast` pill when a retry recovers, and a `Waiting for device · Xs` mono timer when a single step is silent for >= 3s.
- **i18n (`web/src/i18n/*.json`)**:
  - Added and synced `stage.stateReconnecting`, `stage.retryAttempt`, `stage.retryCountdown`, `stage.retryProbing`, `stage.retryProbingElapsed`, `stage.retryRecovered`, and `stage.waitingDevice` across all 8 locales (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`).

## Files Created or Modified
- `server/internal/adb/backup.go`
- `server/internal/adb/homescreen.go`
- `server/internal/adb/homescreen_test.go`
- `server/internal/api/adb_handlers.go`
- `web/src/lib/api.ts`
- `web/src/components/VaultStage.tsx`
- `web/src/styles/editorial.css`
- `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`
- `dev_logs/2026-12-01_backup_retry_ui.md`

## Verification & Testing Results
- `cd server && go test ./internal/adb/... ./internal/api/...`: Passed (`ok droidshadow/server/internal/adb`, `ok droidshadow/server/internal/api`).
- `cd web && npm run build`: Passed (`tsc --noEmit && vite build`).

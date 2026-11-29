# Dev Log: Zero-Footprint Restore Drill, Vault Verify & Safe Sandbox Restore

## 1. Timestamp & Author / Agent
- **Date**: 2026-11-29
- **Author / Agent**: Antigravity (Planning & Execution)

## 2. Context & Motivation
Testing full or partial restores on a primary Android phone can be destructive or require spare hardware. After evaluating an embedded Android VM module and concluding that bundling multi-gigabyte emulator images would break DroidShadow's single-binary architecture and risk leaving plaintext privacy data in virtual disks, we designed and implemented a zero-footprint P0 verification and rehearsal system:
- **Zero-Disk Cryptographic Integrity Verification**: Decrypt and verify all unique pack chunks, whole-file BLAKE3 hashes, homescreen pages, and structured datasets strictly in memory (`io.Discard`).
- **In-Memory Personal Data Markdown Extraction**: Stream-validate 100% of structured records (`contacts`, `sms`, `call_logs`, `calendar`, `installed_apps`, `device_info`) into a byte counter, provide on-demand bounded (~30-record) loopback Markdown previews with deterministic seed resampling, and cache only a sanitized `DRILL_REPORT.md` (zero personal message bodies, names, or phone numbers).
- **Read-Only Target Conflict & Free-Space Diff**: Preview exact `to_create`, `identical`, `conflict` (`skip` vs `overwrite`), and target disk/device free space (`Statfs` / `adb shell df -k`) without modifying any files.
- **Safe File Sandbox Restore**: Optional `/sdcard/DroidShadow_TestRestore/<id>` ADB push preset with `.nomedia` gallery isolation and whitelist-enforced one-click cleanup.

## 3. Technical Decisions Made
- Implemented `repo.Verify`, `repo.VerifyAndExtractStructuredMetrics`, `repo.RenderStructuredSampleMarkdown`, `repo.BuildSanitizedDrillReportMarkdown`, and `repo.DryRunLocalRestore` in `server/internal/repo/` with platform-split disk space helpers (`diskspace_unix.go` / `diskspace_other.go`).
- Added CLI subcommand `droidshadow verify [--repo <path>] [--snapshot <id>] [--json]`.
- Implemented `adb.DryRunRestoreToDevice`, `adb.ValidateSandboxPath`, `Client.GetRemoteAvailableBytes`, `Client.WriteEmptyRemoteFile`, and `Client.CleanupSandboxDir` in `server/internal/adb/dryrun.go`, and added `WriteNoMedia` support to `adb.RestoreToDevice`.
- Added async drill/verify job management, `drill_state` SSE streaming, vault lock/init/unlock automatic state clearing, concurrency guards (`409 Conflict`), loopback-restricted on-demand previews, and sandbox cleanup endpoints in `server/internal/api/drill_handlers.go`.
- Built `web/src/components/DrillReportView.tsx`, upgraded `RestoreModal.tsx` (tiered Segmented Control + numbered sections, context-aware `drillScope="full" | "files"`, Safe Sandbox toggle card + `.nomedia` + cleanup), `SnapshotTimeline.tsx` (global `Dry-Run Snapshot` button), `StructuredViewer.tsx` (offline-capable `Zero-Disk Drill (.md)` button & modal in Personal Data tab), and `DiagnosticsPanel.tsx` (`Vault Integrity Verify` card), wired state in `App.tsx` and `FileExplorer.tsx`, styled in `editorial.css`, and synchronized all 8 locales in `web/src/i18n/*.json` (`530` keys).
- Recorded ADR in `key_decisions/restore_drill_and_verify.md` and synchronized `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, and `README.md`.

## 4. Files Created or Modified
- **Created**:
  - `server/internal/repo/verify.go`
  - `server/internal/repo/drill_markdown.go`
  - `server/internal/repo/dryrun.go`
  - `server/internal/repo/diskspace_unix.go`
  - `server/internal/repo/diskspace_other.go`
  - `server/internal/repo/verify_test.go`
  - `server/internal/adb/dryrun.go`
  - `server/internal/adb/dryrun_test.go`
  - `server/internal/api/drill_handlers.go`
  - `server/internal/api/drill_test.go`
  - `web/src/components/DrillReportView.tsx`
  - `key_decisions/restore_drill_and_verify.md`
  - `dev_logs/2026-11-29_zero_footprint_restore_drill_and_verify.md`
- **Modified**:
  - `server/cmd/droidshadow/main.go`
  - `server/internal/adb/restore.go`
  - `server/internal/api/server.go`
  - `server/internal/api/sse.go`
  - `server/internal/api/restore_handlers.go`
  - `web/src/lib/api.ts`
  - `web/src/components/RestoreModal.tsx`
  - `web/src/components/DiagnosticsPanel.tsx`
  - `web/src/components/FileExplorer.tsx`
  - `web/src/App.tsx`
  - `web/src/styles/editorial.css`
  - `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`
  - `server/internal/webui/dist/*` (rebuilt embedded production assets)
  - `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `README.md`

## 5. Verification & Testing Results
- `cd web && npm run build`: Passed (`tsc --noEmit && vite build`, 0 errors; generated `server/internal/webui/dist/`).
- i18n parity check across all 8 locale files (`513` keys each) and component `t()` key resolution check: Passed.
- `cd server && go test -count=1 ./...`: All packages passed (`adb`, `api`, `chunker`, `crypto`, `launcher`, `repo`, `tlsauth`, `webui`), including new tests in `verify_test.go`, `dryrun_test.go`, and `drill_test.go`.
- CLI smoke test (`init` -> `backup-dir` -> `verify` -> `verify --snapshot latest --json`): Passed with `Status: PASSED` and JSON `"status": "passed"`, with temporary test binaries/directories deleted immediately afterward.

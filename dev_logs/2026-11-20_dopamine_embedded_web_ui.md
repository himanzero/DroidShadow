# Dev Log: "Quiet Luxury" Dopamine Embedded Web UI & Live ADB API

- **Timestamp**: 2026-11-20T23:41:30+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Build an embedded TypeScript + React + Vite management Web UI served directly from the single `driodshadow` Go binary, bringing the "Quiet Luxury" dopamine micro-interaction style (Warm Alabaster / Obsidian Velvet themes, Circular Iris reveal, Bento deduplication victory stats, Time Machine snapshot ribbon, inline file preview, and one-click USB ADB incremental sync) to DriodShadow.

## Technical Decisions Made
- **Backend Preview & Live ADB Endpoints (`server/internal/api`)**:
  - Added `ServerOption` (`WithADBClient`) and `NewServerWithOptions` while preserving `NewServer`.
  - Enhanced `/api/v1/health` with `version`, `chunker`, `cipher`, `kdf`, and `hash_algorithm`.
  - Enhanced `GET /api/v1/snapshots/{id}/file` with `?inline=1` (MIME detection + `nosniff` + `sandbox` CSP) and `?download=1` (`Content-Disposition: attachment`).
  - Added `GET /api/v1/adb/devices`, `POST /api/v1/adb/backup`, and `GET /api/v1/adb/backup/status` (`adb_handlers.go`) with mutex-guarded async job tracking and graceful `Server.Close()`.
- **Dopamine Embedded Web UI (`web/`, `server/internal/webui`)**:
  - Created `web/` with React 19, TypeScript 5 (strict), Vite 6 building straight into `server/internal/webui/dist/`.
  - Implemented strict `en.json` + `zh-Hans.json` i18n, Circular Iris View Transition theme toggle, `LiquidDot`, `EditorialCard` (`28ms` stagger + 3D parallax + specular sheen), `VaultStage` (emblem bounce/halo + USB ADB trigger/progress), `DedupVictoryCard`, `SnapshotTimeline`, `FileExplorer` (tree/search/filters + native `<dialog>` preview), `StructuredViewer`, `DiagnosticsPanel`, and `TokenModal`.
  - Embedded `dist` via `//go:embed all:dist` in `server/internal/webui/webui.go` and mounted it inside `driodshadow serve` (with `--no-ui` opt-out).

## Files Created or Modified
- `server/internal/api/server.go`, `server/internal/api/adb_handlers.go`, `server/internal/api/server_test.go`
- `server/internal/webui/webui.go`, `server/internal/webui/webui_test.go`, `server/internal/webui/dist/*`
- `server/cmd/driodshadow/main.go`
- `web/package.json`, `web/package-lock.json`, `web/tsconfig.json`, `web/vite.config.ts`, `web/index.html`, `web/src/*`
- `key_decisions/web_ui_and_i18n.md`, `dev_logs/2026-11-20_dopamine_embedded_web_ui.md`, `README.md`

## Verification & Testing Results
- `npm run typecheck && npm run build`: Passed (`tsc --noEmit` clean; `vite build` emitted `index.html` 1.47 kB, CSS 15.41 kB / 3.98 kB gzip, JS 277.64 kB / 84.88 kB gzip).
- `go vet ./...` & `go test -count=1 -race -v ./...`: All tests passed across all 6 Go packages (`adb`, `api`, `chunker`, `crypto`, `repo`, `webui`) with zero race warnings.
- Live embedded server smoke test: Built `/tmp/driodshadow_ui_bin`, initialized & populated a test repo, ran `serve`, verified `/`, immutable hashed `/assets/*`, `/api/v1/health`, `/api/v1/snapshots`, and byte-exact `?inline=1` PNG/TXT responses via `curl`, then cleaned up all temporary artifacts.

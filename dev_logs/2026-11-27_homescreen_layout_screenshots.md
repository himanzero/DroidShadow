# Dev Log: Optional ADB Homescreen Layout Screenshots

- **Timestamp**: 2026-11-27T23:06:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Because DriodShadow targets stock non-rooted Android devices, system launcher databases (`/data/data/<launcher_pkg>/databases/`) cannot be read or restored. To still give users a reliable visual reference of their latest homescreen icon layout alongside `installed_apps`, we added an opt-in ADB homescreen screenshot capture flow.

## Technical Decisions Made
1. **Unlocked-Screen Pre-Check, Lock Prompt & Non-Blocking Fallback**:
   - `adb.IsScreenUnlocked` inspects `dumpsys power` and `dumpsys window policy` (including ColorOS/Android 14+ `KeyguardServiceDelegate` `showing=true`, `mIsShowing=true`, `screenState=SCREEN_STATE_OFF`).
   - Added `GET /api/v1/adb/screen-state` so `VaultStage.tsx` pre-checks lock state when homescreen capture is enabled and immediately shows an interactive unlock/skip prompt dialog if the device is locked or asleep; `BackupDevice` also records `ErrScreenLocked` as a non-fatal warning without interrupting file or structured backups.
2. **Minus-One Screen Detection & Status-Bar Exclusion**:
   - Navigates via `KEYCODE_HOME`, probes left for a minus-one page (`minus_one`), then swipes rightwards with no artificial page-count cap.
   - `homescreenBodyHash` decodes each PNG and crops the top 5% status bar region before hashing pixels so clock/battery changes do not cause false diffs or infinite loops on circular launchers.
3. **Isolated Snapshot Storage & GC Safety**:
   - Screenshots are stored as encrypted FastCDC chunks referenced by `Snapshot.HomescreenPages` (not in `Snapshot.Files`, preventing accidental push-back to `/sdcard` on restore) and preserved in `Repo.GC`.
4. **App Inventory Integration**:
   - `HomescreenGallery.tsx` renders a collapsible thumbnail strip and `<dialog>` lightbox at the top of the `App Inventory` tab, falling back to the most recent device snapshot with homescreen screenshots if the selected snapshot skipped capture.

## Files Created or Modified
- `server/internal/adb/homescreen.go` (new)
- `server/internal/adb/homescreen_test.go` (new)
- `server/internal/adb/backup.go`
- `server/internal/repo/types.go`
- `server/internal/repo/gc.go`
- `server/internal/api/adb_handlers.go`
- `server/internal/api/server.go`
- `server/cmd/driodshadow/main.go`
- `web/src/lib/api.ts`
- `web/src/App.tsx`
- `web/src/components/VaultStage.tsx`
- `web/src/components/StructuredViewer.tsx`
- `web/src/components/HomescreenGallery.tsx` (new)
- `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json`
- `docs/ARCHITECTURE.md`

## Verification & Testing Results
- `cd web && npm run build` (`tsc --noEmit && vite build`) — passed, embedded assets updated in `server/internal/webui/dist/`.
- `cd server && go test ./...` — all Go packages passed.

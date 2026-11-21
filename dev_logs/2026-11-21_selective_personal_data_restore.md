# Dev Log: Selective Record-Level Personal Data Restore (Contacts, SMS, Call Logs & Calendar)

- **Timestamp**: 2026-11-21T23:26:00+08:00
- **Author / Agent**: Antigravity

## 1. Context & Objective
Users often want to restore only one specific contact, a few important SMS messages, or selected call/calendar entries onto their phone without triggering a full-dataset sync. This milestone adds fine-grained, record-level selection and single-contact restoration across the Web UI, Go server, and Android Companion App without changing the encrypted vault format or exceeding Android Intent Bundle size limits.

## 2. Key Technical Decisions & Changes
- **Short-Lived Server Filter Registry (`server/internal/api/server.go`, `adb_handlers.go`, `adb/client.go`)**:
  - Extended `POST /api/v1/adb/restore-companion` with optional `record_ids?: Record<string, string[]>`. When provided, the server registers a 30-minute `filter_id` in memory (`registerRestoreFilter`) and passes `--es filter_id` and `--ei selected_count` to Companion via `adb.Client.TriggerCompanionRestore`.
  - Updated `GET /api/v1/snapshots/{id}/structured/{kind}` (`handleSnapshotStructuredGet`) to accept `?filter_id=...` and filter the decrypted JSON array by matching `"id"` (`filterStructuredRecordsByID`), returning `404` for unknown/expired filters.
  - Added unit/API assertions in `server/internal/adb/adb_test.go` and `server/internal/api/restore_test.go`.
- **Android Companion Filter Support (`android/`)**:
  - Updated `DriodShadowClient.fetchStructuredJson` to append `?filter_id=...` when set.
  - Updated `MainViewModel` (`restoreFilterId`, `restoreFilterSelectedCount`, `clearRestoreFilter`) and `MainActivity` (`ACTION_RESTORE_PERSONAL` extras + blue filtered-mode banner in `RestorePersonalCard` with a one-tap "Switch to full dataset" reset button, localized in `en` and `zh-rCN`).
- **Web UI Multi-Select & Single-Contact Restore (`web/src/components/StructuredViewer.tsx`, `api.ts`, `i18n/*.json`)**:
  - Added per-record selection checkboxes across Contacts, SMS, Call Logs, and Calendar views (highlighting selected cards with `--accent`), "Select All / Clear Selection" toolbar toggles, and a **"Restore This Contact to Phone"** button inside the Contact Detail `<dialog>`.
  - Updated the Companion action bar and confirmation `<dialog>` to display selected record counts and pass `record_ids` cleanly.
  - Added 5 new translation keys across all 8 Web UI locales (350 keys each) and synchronized `docs/ARCHITECTURE.md` and `docs/PROTOCOL.md`.

## 3. Files Modified / Created
- `server/internal/adb/client.go`, `server/internal/adb/adb_test.go` (Modified)
- `server/internal/api/server.go`, `server/internal/api/adb_handlers.go`, `server/internal/api/restore_test.go` (Modified)
- `android/app/src/main/kotlin/com/driodshadow/companion/net/DriodShadowClient.kt`, `ui/MainViewModel.kt`, `MainActivity.kt`, `res/values*/strings.xml` (Modified)
- `web/src/lib/api.ts`, `web/src/components/StructuredViewer.tsx`, `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json` (Modified)
- `server/internal/webui/dist/*` (Rebuilt embedded Web UI bundle)
- `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md` (Modified)
- `dev_logs/2026-11-21_selective_personal_data_restore.md` (Created)

## 4. Verification & Test Results
- **Android Unit Tests & Debug APK Build**: `./gradlew testDebugUnitTest assembleDebug` -> `BUILD SUCCESSFUL in 4s`.
- **8-Locale Key Parity & Embedded Web UI Build**: All 8 locale catalogs verified at `350` keys; `cd web && npm run build` (`tsc --noEmit && vite build`) exited `0` (`495ms`).
- **Go Full Test Suite**: `cd server && go test -count=1 ./...` passed across all 8 testable packages (`adb` `0.858s`, `api` `1.649s`, `chunker` `1.717s`, `crypto` `4.002s`, `launcher` `3.416s`, `repo` `2.387s`, `tlsauth` `2.853s`, `webui` `4.532s`).

## 5. Follow-up / Known Limitations
- Selected record IDs are stored in a 30-minute in-memory server map (`restoreFilters`), which keeps Intent payloads small; if the PC server restarts before the user taps Restore on the phone, Companion will show a clean error and the user can switch to full dataset or re-trigger from Web UI.

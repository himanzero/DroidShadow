# Dev Log: Companion Personal Data Restoration (Contacts, SMS, Call Logs & Calendar)

- **Timestamp**: 2026-11-21T18:55:00+08:00
- **Author / Agent**: Antigravity

## 1. Context & Objective
Prior restore workflows handled `/sdcard` files and directories (`repo.RestoreWithOptions`, `adb.RestoreToDevice`, and Web UI `.zip` downloads) plus manual Contacts `.vcf`/`.csv` export, but could not write structured personal datasets (**Contacts**, **SMS**, **Call Logs**, **Calendar Events**) directly back into Android's protected system databases.

Because Android isolates those databases behind `ContentProvider` permissions—and strictly enforces that only the active **Default SMS App** may insert into `Telephony.Sms`—this milestone upgrades **DriodShadow Companion to V3** and connects it end-to-end with the Go server and Embedded Web UI.

## 2. Key Technical Decisions & Changes
- **Android Manifest Permissions & Default SMS Role Stubs (`android/`)**:
  - Declared `WRITE_CONTACTS`, `WRITE_CALL_LOG`, and `WRITE_CALENDAR` in `AndroidManifest.xml`, plus the 4 mandatory Default SMS components (`SmsDeliverReceiver`, `MmsDeliverReceiver`, `HeadlessSmsSendService`, `SmsComposeStubActivity`) in `com.driodshadow.companion.sms.DefaultSmsStubs.kt`.
  - Added `DefaultSmsHelper` using `RoleManager.ROLE_SMS` on Android 10+ (API 29+) and `Telephony.Sms.Intents.ACTION_CHANGE_DEFAULT` on API 24–28, plus a direct `Settings.ACTION_MANAGE_DEFAULT_APPS_SETTINGS` shortcut so users can restore their regular SMS app right after restoring messages.
- **Snapshot Pull & Deduplicated Write-Back Engine (`ContentRestorer.kt`, `DriodShadowClient.kt`, `BackupModels.kt`)**:
  - Added `listSnapshots` (`GET /api/v1/snapshots`) and `fetchStructuredJson` (`GET /api/v1/snapshots/{id}/structured/{kind}`) over both USB (`adb reverse`) and LAN mTLS HTTPS.
  - Implemented `ContentRestorer` with pre-scan deduplication so repeated restores do not duplicate data:
    - **Contacts**: Normalized `display_name` + sorted normalized phones/emails fingerprint; atomic `ContentProviderOperation` batch inserts including phones, emails, organization/title, nickname, addresses, websites, birthday/anniversary/custom events, and notes.
    - **Call Logs**: Deduplicates by `(normalizedNumber, dateMs, type)` and restores `INCOMING`/`OUTGOING`/`MISSED`/`REJECTED`/`BLOCKED`/`VOICEMAIL` rows.
    - **Calendar Events**: Locates a writable local/synced calendar (`CAL_ACCESS_CONTRIBUTOR`), deduplicates `(title, DTSTART, DTEND)`, and inserts timed, all-day, or recurring (`RRULE` + `DURATION`) events with device timezone.
    - **SMS Messages**: Enforces `DefaultSmsHelper.isDefaultSmsApp`, deduplicates `(normalizedAddress, dateMs, body.hashCode())`, and inserts inbox/sent/draft/outbox messages (`READ` + `SEEN=1`).
- **Companion UI & Remote Trigger (`MainViewModel.kt`, `MainActivity.kt`, `values*/strings.xml`)**:
  - Added `ACTION_RESTORE_PERSONAL` intent handling (`server_port`, `token`, `snapshot_id`, `kinds`) and `RestorePersonalCard` Compose UI with snapshot selector chips, dataset filter chips, write-permission requests, conditional Default SMS role banner, progress bar, per-dataset counts (`restored / skipped / failed`), and post-SMS Default Apps reminder (`en` and `zh-rCN`).
- **Go Server ADB Companion Restore API (`server/internal/adb/client.go`, `api/adb_handlers.go`, `api/server.go`)**:
  - Added `adb.Client.TriggerCompanionRestore` with strict `snapshot_id` (`[a-zA-Z0-9._-]`) and `kinds` allowlist validation.
  - Exposed `POST /api/v1/adb/restore-companion` (`202 Accepted`), validating snapshot existence & dataset presence (`400`), Companion APK presence (`404 companion_not_installed`), `adb reverse` setup, and activity launch.
- **Embedded Web UI Integration & 8-Locale i18n (`web/`)**:
  - Added `triggerCompanionRestore` in `web/src/lib/api.ts`, passed `adbDevices` into `StructuredViewer` in `web/src/App.tsx`, and added toolbar **Restore Current Dataset / Restore All Personal Data to Phone** buttons + actionable banners in `StructuredViewer.tsx`.
  - Added 6 new flat translation keys across all 8 Web UI locale JSON files (`en`, `zh-Hans`, `zh-HK`, `zh-TW`, `ja`, `ko`, `fr`, `es`, totaling 336 keys each).
- **Spec Docs Synchronized**:
  - Updated `docs/ARCHITECTURE.md` (V3 Companion section + completed milestone), `docs/PROTOCOL.md`, and `README.md`.

## 3. Files Modified / Created
- `android/app/src/main/kotlin/com/driodshadow/companion/sms/DefaultSmsStubs.kt` (Created)
- `android/app/src/main/kotlin/com/driodshadow/companion/data/ContentRestorer.kt` (Created)
- `android/app/src/test/kotlin/com/driodshadow/companion/data/ContentRestorerTest.kt` (Created)
- `android/app/src/main/AndroidManifest.xml`, `model/BackupModels.kt`, `net/DriodShadowClient.kt`, `ui/MainViewModel.kt`, `MainActivity.kt`, `res/values*/strings.xml` (Modified)
- `server/internal/adb/client.go`, `server/internal/adb/adb_test.go` (Modified)
- `server/internal/api/server.go`, `server/internal/api/adb_handlers.go`, `server/internal/api/restore_test.go` (Modified)
- `web/src/lib/api.ts`, `web/src/App.tsx`, `web/src/components/StructuredViewer.tsx`, `web/src/i18n/{en,zh-Hans,zh-HK,zh-TW,ja,ko,fr,es}.json` (Modified)
- `server/internal/webui/dist/*` (Rebuilt embedded Web UI bundle)
- `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `README.md` (Modified)
- `dev_logs/2026-11-21_companion_personal_data_restore.md` (Created)

## 4. Verification & Test Results
- **Android Unit Tests & Debug APK Build**:
  - `cd android && JAVA_HOME=/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home ./gradlew testDebugUnitTest assembleDebug` -> `BUILD SUCCESSFUL in 8s`.
- **8-Locale Key Parity & Embedded Web UI Build**:
  - Node script verified all 8 `web/src/i18n/*.json` catalogs share identical `336` keys.
  - `cd web && npm run build` (`tsc --noEmit && vite build`) exited `0` (`454ms`).
- **Go Full Test Suite**:
  - `cd server && go test -count=1 ./...` passed across all 8 testable packages (`adb` `1.045s`, `api` `2.203s`, `chunker` `4.032s`, `crypto` `2.939s`, `launcher` `4.777s`, `repo` `5.425s`, `tlsauth` `2.359s`, `webui` `3.473s`).

## 5. Follow-up / Known Limitations
- Because Android enforces runtime consent and `RoleManager.ROLE_SMS` prompts on-screen for writing protected databases, `POST /api/v1/adb/restore-companion` launches Companion on the device rather than silently writing without user visibility; users can also trigger pulls standalone from the phone UI over USB or LAN mTLS.
- On some vendor ROMs, `WRITE_CALL_LOG` or local-account contacts/calendars may require granting additional OEM permission toggles or ensuring at least one local/synced calendar exists before restoring Calendar events.

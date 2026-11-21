# Dev Log: V1 Android Companion App & Web UI Personal Datasets Viewer

- **Timestamp**: 2026-11-21T11:32:30+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Non-root `adb shell` access cannot read system-protected Contacts, SMS, Call Logs, or Calendar databases on modern Android / ColorOS devices. To close this gap, we built the V1 **DriodShadow Companion** Android app in Kotlin + Jetpack Compose and upgraded the PC Web UI's `StructuredViewer` to render all four personal datasets.

## Technical Decisions Made
- **Android Build Toolchain**: Installed `openjdk@17` (`17.0.21.1`), Google `android` CLI (`1.1.16919734`), `platforms/android-36`, and `build-tools/36.0.0`.
- **Android Companion App (`android/`, package `com.driodshadow.companion`)**:
  - `ContentExtractor.kt`: Reads Contacts (`ContactsContract`), SMS (`Telephony.Sms`), Call Logs (`CallLog.Calls`), Calendar Events (`CalendarContract.Events`), and device profile (`Build.*`) safely after explicit runtime permission checks.
  - `DriodShadowClient.kt`: Streams structured JSON datasets over HTTP v1 (`GET /api/v1/health`, `POST /api/v1/sessions/start`, `POST /api/v1/sessions/{id}/structured/{kind}`, `POST /api/v1/sessions/{id}/commit`) over USB (`adb reverse tcp:8765 tcp:8765`) or LAN Wi-Fi (`usesCleartextTraffic="true"`).
  - `HapticEngine.kt` & `Theme.kt`: Implemented semantic haptic feedback (`tap`, `snap`, `toggle`, `success`) and Prism Dopamine light/dark themes (`PrismCobalt`, `PrismViolet`, `PrismCoral`, `PrismEmerald`).
  - Full English (`values/strings.xml`) and Simplified Chinese (`values-zh-rCN/strings.xml`) localization with zero hardcoded UI strings.
- **Web UI Upgrade (`web/src/components/StructuredViewer.tsx`, `web/src/lib/api.ts`, `web/src/i18n/`)**:
  - Added typed views, search filtering, and badges for `contacts`, `sms`, `call_logs`, and `calendar` datasets in both English and Simplified Chinese.

## Files Created or Modified
- `android/**` (Created Kotlin Companion App, Gradle config, resources, and unit tests)
- `web/src/lib/api.ts` (Modified: added `ContactRecord`, `SmsRecord`, `CallLogRecord`, `CalendarEventRecord`)
- `web/src/components/StructuredViewer.tsx` (Modified: added dedicated views and search for personal datasets)
- `web/src/i18n/en.json`, `web/src/i18n/zh-Hans.json` (Modified)
- `server/internal/webui/dist/*` (Rebuilt embedded assets)
- `dev_logs/2026-11-21_android_companion_app_v1.md` (Created)

## Verification & Testing Results
- `./gradlew testDebugUnitTest assembleDebug --no-daemon`: Passed (`BUILD SUCCESSFUL`), unit tests in `BackupModelsTest.kt` passed, emitted `android/app/build/outputs/apk/debug/app-debug.apk` (12 MB).
- `cd web && npm run typecheck && npm run build`: Passed cleanly (`index-SN3UqqLV.js` 314.89 kB).
- `cd server && go vet ./... && go test -count=1 -race ./...`: All 7 Go packages passed cleanly.

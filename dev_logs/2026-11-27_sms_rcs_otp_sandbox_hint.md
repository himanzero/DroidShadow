# SMS / 5G Message (RCS) & OEM OTP Sandbox Hint

- **Timestamp**: 2026-11-27 01:29 +08:00
- **Author / Agent**: Antigravity

## Context & Motivation

During a deep investigation on a ColorOS 16 device (OPPO Find X6 Pro / `PGEM10`), we confirmed why outgoing messages sent after January 2026 did not appear in DriodShadow SMS backups:

1. **5G Messages / RCS (`switch_key_rcs_message=1`)**: Carrier RCS / 5G Messages (blue bubbles) are stored inside the OEM messaging app's private database and signature-protected ContentProviders (e.g., `mms-sms-local`, `com.suntek.mway.rcs.*`), never written to Android's standard `content://sms` table. Android provides no public API for third-party non-root apps to read RCS/5G Messages.
2. **OEM-protected OTP SMS**: ColorOS's `SmsProvider` serves `sms_restricted` to non-default SMS apps, hiding verification/OTP messages even when `READ_SMS` is granted.

To eliminate confusion when users see missing sent 5G Messages or OTP texts in snapshots, we added a restrained, localized informational note in both the Web UI SMS viewer and the Android Companion SMS category card.

## Technical Decisions Made

- **Web UI**: Added a subtle neutral `.alert-banner` notice (`structured.smsSandboxNote`) directly above the SMS message list in `StructuredViewer.tsx`, matching the quiet editorial visual hierarchy without sounding an alarm.
- **Android Companion**: Added a secondary muted `labelSmall` hint (`cat_sms_sandbox_note`) inside `CategoryRow` specifically when `cat.kind == DatasetKind.SMS`.
- **Full 8-Locale i18n Parity**: Added localized strings across all 8 Web UI locales (`en`, `zh-Hans`, `zh-TW`, `zh-HK`, `ja`, `ko`, `es`, `fr`) and all 8 Android resource locales (`values`, `values-zh-rCN`, `values-zh-rTW`, `values-zh-rHK`, `values-ja`, `values-ko`, `values-es`, `values-fr`).
- **Embedded Web UI Sync**: Rebuilt `web/` so `server/internal/webui/dist` reflects the updated bundle.

## Files Created or Modified

- `web/src/components/StructuredViewer.tsx`
- `web/src/i18n/en.json`
- `web/src/i18n/zh-Hans.json`
- `web/src/i18n/zh-TW.json`
- `web/src/i18n/zh-HK.json`
- `web/src/i18n/ja.json`
- `web/src/i18n/ko.json`
- `web/src/i18n/es.json`
- `web/src/i18n/fr.json`
- `server/internal/webui/dist/` (rebuilt embedded Web UI assets)
- `android/app/src/main/kotlin/com/driodshadow/companion/MainActivity.kt`
- `android/app/src/main/res/values/strings.xml`
- `android/app/src/main/res/values-zh-rCN/strings.xml`
- `android/app/src/main/res/values-zh-rTW/strings.xml`
- `android/app/src/main/res/values-zh-rHK/strings.xml`
- `android/app/src/main/res/values-ja/strings.xml`
- `android/app/src/main/res/values-ko/strings.xml`
- `android/app/src/main/res/values-es/strings.xml`
- `android/app/src/main/res/values-fr/strings.xml`
- `README.md`
- `docs/ARCHITECTURE.md`
- `key_decisions/transport_and_adb.md`
- `key_decisions/android_non_root_scope.md`
- `dev_logs/2026-11-27_sms_rcs_otp_sandbox_hint.md`

## Verification & Testing Results

- `cd web && npm run build`: Passed (`tsc --noEmit && vite build`, built in 496ms to `server/internal/webui/dist`).
- `cd server && go test ./...`: Passed across all packages including `driodshadow/server/internal/webui`.
- `cd android && JAVA_HOME=/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home ./gradlew testDebugUnitTest`: Passed (`BUILD SUCCESSFUL in 3s`).
- XML & JSON validation: All 8 Web i18n JSON files and all 8 Android `strings.xml` files parsed cleanly.

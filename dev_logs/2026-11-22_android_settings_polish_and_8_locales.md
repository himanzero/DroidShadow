# Android Settings Section Headers & Full 8-Locale i18n Parity

- **Timestamp**: 2026-11-22T23:53:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation

The newly organized Settings tab in the Android Companion app needed clearer visual hierarchy with prominent section headers, and the Android app previously only had English and Simplified Chinese resources (`values/`, `values-zh-rCN/`), unlike the 8-locale Web UI.

## Technical Decisions Made

- **Prominent Numbered Section Headers (`MainActivity.kt`)**:
  - Added `SettingsSectionHeader` (`01`–`05` step badges, bold titles, and concise subtitles) across all five Settings groups: Language, Wireless Pairing (mTLS), PC Server Connection, Storage Scan & Excludes, and Background Auto-Sync.
- **8-Locale Parity & Stable In-App Switcher (`LocaleHelper.kt`, `MainActivity.kt`, `MainViewModel.kt`, `res/values-*`)**:
  - Added `values-zh-rTW`, `values-zh-rHK`, `values-ja`, `values-ko`, `values-fr`, and `values-es` `strings.xml` matching Web UI's 8 locales (`en`, `zh-Hans`, `zh-TW`, `zh-HK`, `ja`, `ko`, `fr`, `es`).
  - Added `LocaleHelper.wrap` invoked from `attachBaseContext`, synchronous `.commit()` persistence in `MainViewModel.updateAppLocale`, and `Activity.recreate()` on selection so switching languages never crashes `ComponentActivity` or loses preference state.
- **Modern Portrait QR Scanner (`QrScannerActivity.kt`, `AndroidManifest.xml`)**:
  - Replaced ZXing's legacy landscape `CaptureActivity` with a custom portrait Jetpack Compose `QrScannerActivity` wrapping `DecoratedBarcodeView` with a rounded Prism Cobalt/Violet scan frame, animated scan beam, torch toggle, close button, and camera permission prompt.

## Files Created or Modified

- `android/app/src/main/kotlin/com/driodshadow/companion/LocaleHelper.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/QrScannerActivity.kt`
- `android/app/src/main/AndroidManifest.xml`
- `android/app/src/main/kotlin/com/driodshadow/companion/MainActivity.kt`
- `android/app/src/main/kotlin/com/driodshadow/companion/ui/MainViewModel.kt`
- `android/app/src/main/res/values/strings.xml`
- `android/app/src/main/res/values-zh-rCN/strings.xml`
- `android/app/src/main/res/values-{zh-rTW,zh-rHK,ja,ko,fr,es}/strings.xml`
- `docs/ARCHITECTURE.md`
- `dev_logs/2026-11-22_android_settings_polish_and_8_locales.md`

## Verification & Testing Results

- `cd android && ./gradlew testDebugUnitTest assembleDebug`: unit tests and Debug APK build passed cleanly across all 8 resource locales.

# Key Decisions: Android Non-Root Scope & Sandbox Boundaries

## Decision 1: Transparent Non-Root Storage & Personal Data Scope
- **Status**: Accepted
- **Context**: DriodShadow targets stock, non-rooted Android devices. Android Scoped Storage (Android 11+) and OEM security hardening impose hard boundaries that differ between ADB (`shell` UID 2000) and the Android Companion app (`u0_a*` app sandbox).
- **Decision Outcome**:
  - **Shared storage (`/sdcard`)**: Both ADB pull and the Companion app (with `MANAGE_EXTERNAL_STORAGE` on Android 11+) back up full `/sdcard` shared storage using unified Glob exclude rules (`excludes.json`).
  - **App-private external storage (`Android/data`, `Android/obb`)**: Accessible only over ADB (`shell` UID, subject to OEM SELinux rules); wireless `protocol-v1` snapshots automatically inherit prior `adb` baseline entries on the server rather than silently dropping them.
  - **Structured Personal Data (`Contacts`, `SMS`, `Call Logs`, `Calendar`)**: Extracted via standard Android `ContentResolver` APIs in the Companion app after explicit runtime permission grants, with idempotent restore (including temporary `RoleManager.ROLE_SMS` elevation for SMS write-back).
- **Alternatives Considered & Why Rejected**:
  - *Require root (`su`) or unlocked bootloader*: Violates the core zero-friction non-root product goal for everyday Android users.
  - *Attempt `adb backup` for system/OEM messaging apps*: Deprecated since Android 12 and explicitly disabled (`allowBackup=false`) on OEM system apps such as `com.android.mms`.
- **Consequences**: Clean, reliable, policy-compliant backups on stock Android devices with predictable cross-transport incremental baselines.

## Decision 2: Standard SMS (`content://sms`) Scope & Explicit UI Notice for 5G Messages (RCS) and OEM-Protected OTP
- **Status**: Accepted
- **Context**: Forensic verification on ColorOS 16 (OPPO Find X6 Pro / `PGEM10`) confirmed two non-root OS/OEM SMS boundaries:
  1. **5G Messages / RCS** (`switch_key_rcs_message=1`, blue bubbles) are stored inside the OEM messaging app's private database and signature-protected ContentProviders (`mms-sms-local`, `com.suntek.mway.rcs.*` requiring `oppo.permission.OPPO_COMPONENT_SAFE`) and are never inserted into Android's standard `content://sms` table. Android provides no public API for third-party non-root apps to read RCS/5G Messages.
  2. **OEM-protected OTP SMS**: Non-default SMS apps reading `content://sms` on ColorOS receive the `sms_restricted` view, which hides verification/OTP messages even when `READ_SMS` is granted.
- **Decision Outcome**:
  - Keep `ContentExtractor.extractSms` strictly on the public `Telephony.Sms.CONTENT_URI` API without hacks or unsupported OEM bypasses.
  - Surface a subtle, localized informational note across all 8 locales in both the Web UI SMS viewer (`structured.smsSandboxNote`) and the Android Companion SMS category card (`cat_sms_sandbox_note`) so users clearly understand that 5G Messages (RCS) and OEM-protected OTP codes require the built-in system backup (or disabling 5G Messages for future standard SMS capture).
- **Alternatives Considered & Why Rejected**:
  - *Prompt users to temporarily set DriodShadow as Default SMS App during every backup*: Disruptive UX for routine background/one-click backups, and still cannot access carrier 5G Messages/RCS stored in OEM-private databases.
  - *Silence the limitation*: Causes user confusion when outgoing 5G Messages do not appear under the Sent SMS filter.
- **Consequences**: Honest, transparent UX aligned with Android's security model, zero brittle OEM workarounds, and clear user guidance.

# Hardware Device Identity Sync, Strict Baseline Isolation, and Timeline Device Badges

- **Timestamp**: 2026-11-28T21:58:00+08:00
- **Author / Agent**: Antigravity (Swarm: `server-dev`, `android-dev-2`, `web-dev`, `verifier`)

## Context & Motivation

Previously, Android Companion wireless backups constructed `device_id` from `${manufacturer}-${model}` (without a per-install discriminator), and the Go server's `resolveBaseline` in `server/internal/adb/backup.go` fell back to fuzzy `sameDeviceModel(...)` matching across `protocol-v1` snapshots. In a multi-device vault containing two phones of the same model (e.g., two OPPO Find X6 Pro or Pixel devices), this allowed wireless snapshots to collide on the same `device_id` and caused ADB backups to cross-contaminate file baselines and personal structured data between distinct physical devices. Meanwhile, snapshot timeline cards in the Web UI did not clearly surface device identity.

## Technical Decisions Made

1. **PC-Verified Hardware Identity Lookup & Intent Propagation (`server/internal/adb/`, `server/internal/api/`)**:
   - Added `DeviceIdentity` (`hardware_device_id`, `device_model`), `ResolveHardwareSerial` (`ro.serialno`/`ro.boot.serialno` -> mDNS serial -> non-wireless USB serial, rejecting ephemeral `host:port` endpoints and unsafe characters), `ResolveDisplayModel`, and `ResolveDeviceIdentity` in `server/internal/adb/client.go`.
   - Added `GET /api/v1/adb/device-identity` gated by `isLoopbackOrMTLS(r)` (accessible over loopback or authenticated mTLS whether the vault is locked or unlocked). It probes online ADB devices in parallel, ignores unreachable wireless zombie endpoints, deduplicates transports by hardware serial (so the same phone attached over USB + Wi-Fi counts as one device), and returns `200 OK` (`{"hardware_device_id","device_model"}`), `404 Not Found` (`code: "no_adb_device"`), or `409 Conflict` (`code: "multiple_adb_devices"`).
   - Propagated `--es hardware_device_id <quoted>` and `--es hardware_device_model <quoted>` (with flag/shell-injection validation via `validateHardwareDeviceID` / `validateHardwareDeviceModel` + `ShellQuote`) on `TriggerCompanionSync` (`ACTION_SYNC_NOW`) and `TriggerCompanionRestore` (`ACTION_RESTORE_PERSONAL`), and included `hardware_device_id` and `device_model` in `POST /api/v1/adb/install-companion` responses when resolvable.
2. **Strict Baseline Isolation (`server/internal/adb/backup.go`)**:
   - Removed the `sameDeviceModel` helper and model-based fallback branch from `resolveBaseline`, retaining exact identity matching (`DeviceID`, `AltDeviceIDs`, `transportSerial`, `extractMDNSSerial`) and layered `adb` + `protocol-v1` + `incomplete` merging strictly within the same device identity.
3. **Android Companion Persistent Hardware Identity & Confirmation Flow (`android/`)**:
   - Introduced `DeviceIdentityStore` backed by dedicated `SharedPreferences("droidshadow_identity", Context.MODE_PRIVATE)` (with `android:allowBackup="false"` already enforced) persisting `hardware_device_id`, `hardware_synced_at`, `hardware_device_model`, and a lazily generated 6-character lowercase hex `fallback_suffix` (`SecureRandom`).
   - Enforced strict two-tier `resolveEffectiveDeviceId(manufacturer, model)` resolution across all call sites (mTLS pairing, manual sync, background `WorkManager` sync, and remote PC ADB trigger) with **zero legacy `MTLSStore.deviceId` fallback**: bound `hardware_device_id` when confirmed, otherwise `${slug(manufacturer)}-${slug(model)}-${fallback_suffix}` (or `android-companion-${fallback_suffix}`).
   - Added incoming ADB Intent extra capture (`hardware_device_id`, `hardware_device_model`) in `MainActivity.kt` (`onCreate` and `onNewIntent`) and manual `DroidShadowClient.fetchAdbDeviceIdentity` (`GET /api/v1/adb/device-identity`, handling 200/404/409).
   - Added `HardwareIdentityConfirmDialog` (first-time binding confirmation, silent no-op on exact match, mismatch warning with Replace / Keep Current, `HapticEngine.success()` on bind) and a Settings `DeviceIdentityCard` (section `02`) showing Bound (emerald) / Unbound (amber) status and a **Sync Hardware ID from PC** action.
   - Synced all 27 new string keys across all 8 Android locale files (`values`, `values-zh-rCN`, `values-zh-rHK`, `values-zh-rTW`, `values-ja`, `values-ko`, `values-fr`, `values-es`).
4. **Web UI Snapshot Timeline Device Badges (`web/`)**:
   - Updated `SnapshotTimeline.tsx` and `editorial.css` to render a compact device row (`SmartphoneIcon`, primary `device_model` falling back to `device_id` or localized `timeline.unknownDevice`, plus a middle-ellipsized monospace `device_id` pill when both exist and differ) with full `device_model · device_id` tooltips compatible with both Prism Pearl and Prism Twilight themes.
   - Synced `timeline.unknownDevice` and `timeline.deviceTooltip` across all 8 Web i18n locale files and rebuilt `server/internal/webui/dist/`.

## Files Created or Modified

- `server/internal/adb/client.go`: Added `DeviceIdentity`, hardware serial/model resolvers, strict validation, and Intent extra propagation on `TriggerCompanionSync` / `TriggerCompanionRestore`.
- `server/internal/adb/backup.go`: Removed `sameDeviceModel` fuzzy baseline fallback.
- `server/internal/api/server.go` & `server/internal/api/adb_handlers.go`: Registered and implemented `GET /api/v1/adb/device-identity`, propagated `DeviceIdentity` in backup/sync/restore handlers, and added identity fields to `install-companion` responses.
- `server/internal/adb/adb_test.go` & `server/internal/api/adb_identity_test.go`: Added unit tests for same-model baseline isolation, Intent extra validation/propagation, and `GET /api/v1/adb/device-identity` (200/404/409/403/401/mTLS/locked vault).
- `android/app/src/main/kotlin/com/droidshadow/companion/net/DeviceIdentityStore.kt`: Created persistent two-tier device identity store and candidate evaluator.
- `android/app/src/main/kotlin/com/droidshadow/companion/model/BackupModels.kt` & `net/DroidShadowClient.kt`: Added `AdbDeviceIdentityResp`, `AdbDeviceIdentityResult`, `fetchAdbDeviceIdentity`, and explicit `deviceId` parameter on `triggerPcAdbBackup`.
- `android/app/src/main/kotlin/com/droidshadow/companion/sync/BackgroundSyncWorker.kt` & `ui/MainViewModel.kt`: Unified all `device_id` call sites onto `DeviceIdentityStore` and added confirmation & PC sync actions.
- `android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt` & `ui/theme/Theme.kt`: Added Intent extra handling, `HardwareIdentityConfirmDialog`, Settings `DeviceIdentityCard`, and `PrismAmber` color token.
- `android/app/src/main/res/values*/strings.xml`: Synced 27 new keys across all 8 Android locales (166 total keys per locale).
- `android/app/src/test/kotlin/com/droidshadow/companion/net/DeviceIdentityStoreTest.kt` & `DroidShadowClientIdentityTest.kt`: Added unit tests for store resolution, persistence, candidate evaluation, and HTTP response parsing.
- `web/src/components/SnapshotTimeline.tsx`, `web/src/styles/editorial.css`, `web/src/i18n/*.json`, & `server/internal/webui/dist/`: Added timeline device badges, theme-aware styling, 8-locale strings, and rebuilt embedded Web UI assets.
- `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `key_decisions/transport_and_adb.md`, `README.md`, & `dev_logs/2026-11-28_hardware_device_identity_sync.md`: Synchronized architecture, protocol, ADR, README, and dev log documentation.

## Verification & Testing Results

- `cd server && go test ./...`: PASS (all 8 Go packages green, including `internal/adb` and `internal/api`).
- `cd web && npx tsc --noEmit && npm run build`: PASS (0 TypeScript errors, 108 modules transformed, `server/internal/webui/dist/` rebuilt cleanly).
- `cd android && ./gradlew testDebugUnitTest assembleDebug`: PASS (`BUILD SUCCESSFUL`).
- Cross-platform contract & i18n parity audit: Verified identical `/api/v1/adb/device-identity` schema/status codes (200/404/409), Intent extra keys (`hardware_device_id`, `hardware_device_model`), zero remaining `sameDeviceModel` or legacy `MTLSStore.deviceId` fallback paths, and 100% key parity across all 8 Android locales and all new Web locale keys.

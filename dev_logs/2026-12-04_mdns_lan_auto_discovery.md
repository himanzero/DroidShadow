# Dev Log: mDNS Auto-Discovery for Paired LAN mTLS Endpoint

- **Timestamp**: 2026-12-04T00:40:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
When a paired desktop host changes its LAN IP address (for example, via DHCP lease renewal or switching Wi-Fi networks), the Android Companion app continued attempting mTLS connections (such as **Start PC ADB Backup**, **Sync Now**, or **Restore**) against the stale cached `server_url` (e.g., `192.x.x.86:8766`), resulting in connection timeouts/failures even when the desktop server was running normally on the new IP (`192.168.5.247:8766`).

## Technical Decisions Made
1. **Desktop mDNS Advertisement (`server/internal/mdns`)**:
   - Added `internal/mdns` using `github.com/grandcat/zeroconf` to advertise `_droidshadow._tcp.local.` on the active LAN mTLS port (`boundTLSPort`).
   - Included `ca_fp=<64-hex-ca-fingerprint>` and `v=1` in DNS-SD TXT records so paired Android clients can uniquely identify their bound desktop host without blindly connecting to other DroidShadow instances on the same LAN.
   - Added a background IP-change watcher (`ipWatchInterval = 30s`) to re-register the mDNS service whenever active host LAN IPv4 addresses change, and hooked `Shutdown()` into server teardown.
2. **Dynamic Server Certificate SAN Refresh (`server/internal/tlsauth`)**:
   - Updated `Manager.TLSConfig()` to provide `GetCertificate` (`currentServerCertificate`) alongside `Certificates` so that if the host acquires a new LAN IPv4 while running, `server.crt` is automatically re-signed with updated IP SANs on the next TLS handshake without requiring a server restart.
3. **Android Companion Auto-Discovery & Transparent Reconnect (`LanDiscovery.kt`, `MainViewModel.kt`, `MTLSStore.kt`)**:
   - Added `CHANGE_WIFI_MULTICAST_STATE` to `AndroidManifest.xml` and `MTLSStore.updateServerUrl()` to persist refreshed LAN URLs.
   - Implemented `LanDiscovery.discoverBoundServer()` using Android `NsdManager` with serialized service resolution, optional `WifiManager.MulticastLock`, IPv4 preference, and strict `ca_fp` matching against `MTLSStore.state().caFingerprint`.
   - Integrated `refreshBoundLanUrlIfNeeded()` in `MainViewModel.init` and `withLanAutoRediscovery()` around `triggerPcAdbBackup`, `fetchPcAdbBackupStatus`, `testConnection`, `startSession`, and `listSnapshots` so connection failures against a stale LAN `https://` URL automatically trigger mDNS rediscovery, persist the new URL, and retry once.

## Files Created or Modified
- `server/go.mod`, `server/go.sum` (added `github.com/grandcat/zeroconf`)
- `server/internal/mdns/mdns.go` (new)
- `server/internal/mdns/mdns_test.go` (new)
- `server/internal/tlsauth/tlsauth.go`
- `server/cmd/droidshadow/main.go`
- `android/app/src/main/AndroidManifest.xml`
- `android/app/src/main/kotlin/com/droidshadow/companion/net/LanDiscovery.kt` (new)
- `android/app/src/main/kotlin/com/droidshadow/companion/net/MTLSStore.kt`
- `android/app/src/main/kotlin/com/droidshadow/companion/ui/MainViewModel.kt`
- `docs/ARCHITECTURE.md`
- `docs/PROTOCOL.md`
- `android/app/build.gradle.kts`, `android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt`, `server/internal/api/server.go`, `web/src/App.tsx`, `server/internal/webui/dist/` (bumped version to `0.1.2 (002)`, `versionCode = 4`)

## Verification & Testing Results
- `cd server && go test ./...`: all packages passed (`internal/adb`, `internal/api`, `internal/chunker`, `internal/crypto`, `internal/launcher`, `internal/mdns`, `internal/repo`, `internal/tlsauth`, `internal/webui`).
- `cd android && ./gradlew testDebugUnitTest assembleDebug`: `BUILD SUCCESSFUL` (all unit tests and debug APK build passed).

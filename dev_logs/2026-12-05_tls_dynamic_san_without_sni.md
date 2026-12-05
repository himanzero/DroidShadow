# 2026-12-05 — Fix Dynamic LAN Server Certificate Refresh for No-SNI IP Connections

## Timestamp & Author / Agent
- **Date**: 2026-12-05 21:24 CST
- **Agent**: Antigravity

## Context & Motivation
- When the Android Companion app connected to the PC server by IP literal (e.g., `https://192.168.2.86:8766`) for health checks (`testConnection`) or backups, TLS verification failed with `hostname 192.168.2.86 not verified`.
- Although `server/internal/tlsauth/tlsauth.go` (`TLSConfig()`) configured `GetCertificate: m.currentServerCertificate` to dynamically regenerate the server certificate when the host's LAN IPv4 addresses change, it also populated `Certificates: []tls.Certificate{cert}` at startup.
- In Go's `crypto/tls` (`Config.getCertificate`), `GetCertificate` is skipped whenever `len(c.Certificates) > 0` and `clientHello.ServerName == ""` (which is always true for IP-literal HTTPS connections because TLS SNI does not carry IP addresses). As a result, the server continued serving the stale startup certificate with the old LAN IP SAN.

## Technical Decisions Made
- Updated `Manager.TLSConfig()` in `server/internal/tlsauth/tlsauth.go` to configure `GetConfigForClient` alongside `Certificates` and `GetCertificate`.
  - `GetConfigForClient` is invoked by `crypto/tls` on every incoming `ClientHello` regardless of whether SNI (`ServerName`) is present.
  - When `m.currentServerCertificate()` returns the same leaf certificate as the initial `cert`, `GetConfigForClient` returns `nil, nil` with zero extra allocations.
  - When the host's LAN IPs change and `m.currentServerCertificate()` regenerates the server certificate, `GetConfigForClient` clones the base `tls.Config` and swaps in the refreshed `Certificates` slice.
  - Keeping `Certificates` non-empty preserves compatibility with `httptest.Server.StartTLS()` (which otherwise injects `httptest`'s self-signed localhost certificate when `len(Certificates) == 0`).

## Files Created or Modified
- `server/internal/tlsauth/tlsauth.go`: Added `GetConfigForClient` to `Manager.TLSConfig()` to ensure dynamic SAN refresh runs for IP-literal (no-SNI) TLS handshakes.
- `server/internal/tlsauth/tlsauth_test.go`: Added `TestTLSConfigRefreshesStaleCertWithoutSNI` to verify that a stale cached/on-disk server certificate is refreshed over an IP-literal `httptest` TLS connection without SNI.
- `docs/ARCHITECTURE.md`: Synced `GetConfigForClient` / `GetCertificate` SAN refresh documentation.
- Version bump to `0.1.2 (004)` (`versionCode = 6`, `CFBundleVersion = 004`): Updated `android/app/build.gradle.kts`, `android/app/src/main/kotlin/com/droidshadow/companion/MainActivity.kt`, `server/internal/api/server.go`, `web/src/App.tsx`, `server/internal/webui/dist/`, and `scripts/build_macos_app.sh`.
- `dev_logs/2026-12-05_tls_dynamic_san_without_sni.md`: Recorded this fix and version bump.

## Verification & Testing Results
- `cd server && go test ./internal/tlsauth/... -v`: Passed (`TestManagerLifecyclePairingRevocationAndMTLS`, `TestTLSConfigRefreshesStaleCertWithoutSNI`).
- `cd server && go test ./...`: All Go server packages passed.

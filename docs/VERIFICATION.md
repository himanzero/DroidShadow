# Verification Matrix

Canonical build, test, parity, and drill commands for DroidShadow. Run every applicable check before proposing a commit or cutting a release.

## 1. Automated Test & Build Gates

| Area | Check | Exact Command | Required Before |
| :--- | :--- | :--- | :--- |
| **Go Server** | Full unit & integration test suite | `cd server && go test ./...` | Every commit touching `server/` |
| **Go Server** | Race detector on core packages | `cd server && go test -race ./internal/repo ./internal/api ./internal/adb ./internal/tlsauth ./internal/mcp ./internal/launcher` | Concurrency, SSE, transport, MCP, or vault changes |
| **Go Server** | Single-binary compile check | `cd server && go build ./cmd/droidshadow` | Every commit touching `server/` or `web/` |
| **Web UI** | TypeScript strict typecheck | `cd web && npm run typecheck` | Every commit touching `web/` |
| **Web UI** | Production bundle into `server/internal/webui/dist/` | `cd web && npm run build` | Every commit touching `web/` (before `go test`/`go build`) |
| **Android Companion** | Kotlin unit tests (FastCDC, BLAKE3, identity, protocol) | `cd android && ./gradlew testDebugUnitTest` | Every commit touching `android/` |
| **Android Companion** | Companion APK build & bundling | `./scripts/build_android_apk.sh` | Companion feature milestones & releases |
| **macOS Host** | Native Swift menu bar `.app` bundle (with optional `--adb <path>`) | `./scripts/build_macos_app.sh` | Changes to `macos/`, `AppIcon.iconset`, or release builds |

## 2. Localization & Hygiene Gates

| Check | Exact Command / Verification | Required Before |
| :--- | :--- | :--- |
| **Web 8-Locale Key Parity** | `node -e 'const fs=require("fs"),p="web/src/i18n",en=Object.keys(JSON.parse(fs.readFileSync(p+"/en.json")));for(const f of fs.readdirSync(p).filter(x=>x.endsWith(".json")&&x!=="en.json")){const k=Object.keys(JSON.parse(fs.readFileSync(p+"/"+f)));const m=en.filter(x=>!k.includes(x)),e=k.filter(x=>!en.includes(x));if(m.length||e.length){console.error(f,{missing:m,extra:e});process.exit(1)}}console.log("All 8 web locales in parity:",en.length,"keys")'` | Any Web UI string change |
| **Android 8-Locale Key Parity** | Verify all 8 `android/app/src/main/res/values*/strings.xml` files match `values/strings.xml` keys | Any Android UI string change |
| **Cross-Language FastCDC / BLAKE3 Parity** | Run both `cd server && go test ./internal/chunker` and `cd android && ./gradlew testDebugUnitTest` | Any chunker or hashing change |
| **Zero Scratch Residue** | `git status` shows no `*.shadowrepo/`, temp scripts, or untracked build clutter | Every commit |

## 3. Storage, Security & Restore Drills

| Drill | Procedure / Command | Required Before |
| :--- | :--- | :--- |
| **Zero-Disk Vault Integrity Verify** | `droidshadow verify --repo <test-vault>` (or Web UI Settings -> **Vault Integrity Verify**) | Any change to `internal/repo`, `internal/crypto`, or `internal/chunker` |
| **Zero-Write Dry-Run & Sanitized Report Check** | Run **Dry-Run Snapshot** in Time Machine; confirm `DRILL_REPORT.md` contains zero plaintext PII and clears on `vault/lock` | Any change to drill, structured viewers, or vault lifecycle |
| **Safe Sandbox Physical Device Rehearsal** | Restore test folder to `/sdcard/DroidShadow_TestRestore/<id>` (with `.nomedia`), verify files, then run **Cleanup Sandbox** | Any change to `adb.RestoreToDevice` or `cleanup-sandbox` |
| **Spec Line-Budget Check** | `wc -l .agents/rules/invariants.md docs/ARCHITECTURE.md docs/ROADMAP.md` (`invariants.md < 40`, `ARCHITECTURE.md < 150`, `ROADMAP.md < 100`) | Any spec doc edit |

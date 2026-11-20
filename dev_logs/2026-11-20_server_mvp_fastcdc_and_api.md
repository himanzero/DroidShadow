# Dev Log: Go PC Server MVP (FastCDC, Encrypted Pack Repo, HTTP Protocol & CLI)

- **Timestamp**: 2026-11-20T22:25:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Implement the foundational Go PC server MVP under `server/`, establishing the deduplicated encrypted storage engine, snapshot/restore mechanics, v1 HTTP sync protocol, and CLI tool before building the embedded Web UI and Android companion client.

## Technical Decisions Made
- **Pure-Go Dependency Stack**: Initialized `driodshadow/server` (`go1.27.4 darwin/arm64`) with `github.com/klauspost/compress` (Zstd), `lukechampine.com/blake3`, and `golang.org/x/crypto` (Argon2id) with zero CGo dependencies for seamless cross-platform single-binary builds.
- **Deterministic FastCDC (`internal/chunker`)**: Derived a fixed 256-entry 64-bit Gear table from `SHA-256("driodshadow-fastcdc-gear-v1:" + i)` with normalized masks (`maskS` / `maskL`) and 64-byte warmup over `[512 KiB, 1 MiB, 4 MiB]` bounds so the future Kotlin client will compute identical boundaries.
- **Key Wrapping & AEAD (`internal/crypto`)**: Implemented Argon2id master-key wrapping bound to `repo_id` via AAD, plus AES-256-GCM sealing/opening with context AADs (`chunk:<hash>`, `snapshot:<id>`).
- **Encrypted Pack Storage & Incremental Snapshots (`internal/repo`)**: Built self-describing `"DSCK"` pack files with 64 MiB rotation, conditional Zstd compression (bypassing incompressible media), crash-resilient append-only NDJSON chunk index (`index/chunks.idx`), incremental directory backup (`Size + MtimeNs` manifest skipping + FastCDC chunk reuse), and traversal-safe snapshot restoration.
- **HTTP v1 Protocol & CLI (`internal/api`, `cmd/driodshadow`)**: Exposed session lifecycle (`start`, `manifest`, `chunks/exists`, `PUT /chunks/{hash}`, `files`, `structured/{kind}`, `commit`), snapshot/file/structured retrieval, optional Bearer token auth (`subtle.ConstantTimeCompare`), and CLI commands (`init`, `backup-dir`, `snapshots`, `restore`, `serve`).

## Files Created or Modified
- `server/go.mod`, `server/go.sum`
- `server/internal/chunker/fastcdc.go`, `server/internal/chunker/fastcdc_test.go`
- `server/internal/crypto/crypto.go`, `server/internal/crypto/crypto_test.go`
- `server/internal/repo/types.go`, `server/internal/repo/index.go`, `server/internal/repo/repo.go`, `server/internal/repo/backup.go`, `server/internal/repo/repo_test.go`
- `server/internal/api/session.go`, `server/internal/api/server.go`, `server/internal/api/server_test.go`
- `server/cmd/driodshadow/main.go`
- `key_decisions/storage_and_fastcdc.md`
- `dev_logs/2026-11-20_server_mvp_fastcdc_and_api.md`

## Verification & Testing Results
- `go vet ./...`: Passed with zero warnings.
- `go test -count=1 -race ./...`: All tests passed across all 4 tested packages (`internal/chunker`, `internal/crypto`, `internal/repo`, `internal/api`), including `98.15%` chunk reuse on the FastCDC insertion shift-invariance test (`53/54` chunks reused), concurrent pack writes/reads under `-race`, path traversal rejection, and full vs. incremental HTTP sync sessions.
- End-to-end CLI smoke test (`init` -> `backup-dir` full -> `backup-dir` incremental -> `snapshots` -> `restore` -> `diff -r`): Confirmed `unchanged=2, changed=0, uploaded=0, saved=56` on the incremental run and byte-for-byte match on restored files. Temporary smoke directory and test binary were removed after verification.

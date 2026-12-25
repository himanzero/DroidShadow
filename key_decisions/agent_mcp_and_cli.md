# Key Decisions: Local AI Agent Integration (MCP & CLI)

## Built-In Pure-Go MCP Server + L0–L3 Guardrails
- **Status**: Accepted (`2026-12-24`)
- **Context**: Users want popular desktop and terminal AI agents (Claude Desktop, Claude Code, Cursor, Windsurf, Antigravity, Codex) to inspect devices, trigger backups/verifications, search snapshot paths, and export files safely without installing Python/Node bridges or exposing vault passphrases and raw personal data to cloud LLMs.
- **Decision**:
  1. Ship a zero-dependency pure-Go MCP server (`server/internal/mcp`) supporting **both** loopback-only **Streamable HTTP (`POST /mcp`)** (in-process transport with DNS-rebinding `Host` and CSRF `Origin` checks, completely independent of app install path) and **stdio (`droidshadow mcp`)** backed by `launcher.DiscoverRunningServer` (`runtime.json` -> `127.0.0.1:8765`, `5s` timeout) plus an auto-updated app-private stable symlink at `os.UserConfigDir()/DroidShadow/bin/droidshadow` (skipping ephemeral `go run` binaries, and automatically removed when AI Agent access is disabled).
  2. Replace `active.ListSnapshots()` in `handleHealth` with zero-decryption `Repo.SnapshotCount()` so `/api/v1/health` responds in `< 1ms` even on vaults with tens of thousands of chunks.
  3. Consolidate DroidShadow's ~40 HTTP v1 routes into 12 workflow-oriented semantic tools and 4 resources so LLMs do not choke on raw REST pagination, SSE polling, or multi-step state machines.
  4. Enforce a 4-tier loopback-only policy persisted in `data/agent_policy.json` (`GET/PUT /api/v1/agent/policy`; corrupt/unreadable policy files fail closed with all tiers disabled):
     - **L0 (Read-Only)**: status, devices, snapshots, file path search, zero-disk verify/dry-run (`cancel` requires L1), `dry_run: true` GC preview.
     - **L1 (Safe Operations)**: ADB backup, Companion sync, Wi-Fi ADB connect/restart, excludes, local (`skip` + protected system/credential path blocklist) or sanitized Safe Sandbox export.
     - **L2 (Opt-In Sensitive Personal Data)**: default OFF; per-category opt-in (`contacts`, `sms`, `call_logs`, `calendar`), capped at 50 records per call, with unconditional SMS OTP regex masking (not overridable by LLM arguments).
     - **L3 (Human-Only)**: Vault unlock/passphrase, snapshot deletion, destructive GC compaction, live `/sdcard` overwrite, and mTLS device revocation are never exposed as MCP tools.
  4. Enhance CLI (`status`, `devices`, `snapshots`) with `--json` and daemon auto-attach, and ship a portable end-user skill at `integrations/agent-skill/SKILL.md`.
- **Rejected Alternatives**:
  - *Auto-generating 1:1 OpenAPI-to-MCP wrappers*: Bloats LLM tool context, breaks on async SSE jobs and binary streams, and cannot express L0–L3 privacy boundaries.
  - *External Node.js/Python MCP sidecar*: Violates DroidShadow's zero-dependency single-binary goal.
  - *Accepting vault passphrase in MCP args*: Leaks master secrets into cloud LLM chat histories and agent transcripts.
- **Trade-offs & Consequences**:
  - Requires DroidShadow desktop (`droidshadow` / `droidshadow serve`) to be running and manually unlocked by the human for vault-dependent tools; fail-closed `vault_locked` responses guide the agent to prompt the user cleanly.
  - Generalizing this local HTTP/SSE -> semantic MCP + permission firewall architecture for arbitrary third-party apps is intentionally spun out into a separate project (`agentgate`) rather than bloating DroidShadow.

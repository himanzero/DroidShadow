---
name: droidshadow-operator
description: >-
  Operate a local DroidShadow Android backup daemon via its built-in MCP server
  (`droidshadow mcp`) or JSON CLI (`droidshadow status/devices/snapshots --json`).
  Use when checking connected Android devices, triggering incremental backups,
  running zero-disk integrity verification, previewing GC savings, searching
  snapshot files, or exporting files safely.
---

# DroidShadow Operator Skill

Operate DroidShadow safely through its built-in MCP tools or daemon-attached JSON CLI without ever asking for or handling the user's vault passphrase.

## 1. Quick Start

### Preferred: MCP Streamable HTTP (`http://127.0.0.1:8765/mcp`, Zero Binary Path)
Configure any HTTP-capable MCP client (Cursor, Windsurf, Antigravity, Claude Code, Codex) with:
```json
{
  "mcpServers": {
    "droidshadow": {
      "url": "http://127.0.0.1:8765/mcp"
    }
  }
}
```
Or for stdio-only clients, use the auto-maintained stable binary symlink shown in DroidShadow Web UI -> **Settings -> AI Agents (MCP & CLI)** (`droidshadow mcp`).

### Terminal CLI Fallback (Auto-Attaches to Running Desktop Daemon)
```bash
droidshadow status --json
droidshadow devices --json
droidshadow snapshots --json
```

## 2. Standard Workflows

1. **Always start with `droidshadow_status`** (or `droidshadow status --json`):
   - Confirm `health.vault_state == "unlocked"`.
   - If `vault_locked`, **never ask the user for their vault passphrase in chat**; ask them to unlock the vault directly in the DroidShadow desktop app.
2. **Backup + Zero-Disk Integrity Verification**:
   - Call `droidshadow_devices` (`include_mdns: true` if wireless) to verify a ready device.
   - Call `droidshadow_backup` (`action: "start"`, `wait: true` or poll `action: "status"`).
   - Call `droidshadow_verify` (`action: "verify"`, `wait: true`) to obtain the sanitized zero-PII `DRILL_REPORT.md`.
3. **Find & Safely Export Files**:
   - Call `droidshadow_search_files` (`snapshot_id: "latest"`, `query: "..."`).
   - Call `droidshadow_export` with `target: "local"` + `dest_dir` (conflict policy is always non-destructive `skip`) or `target: "sandbox"` (confined to `/sdcard/DroidShadow_TestRestore/<short-id>` with `.nomedia`).
4. **Storage Hygiene**:
   - Call `droidshadow_gc_preview` (`keep_last: N`) to preview reclaimable space without modifying disk.
   - Call `droidshadow_excludes` (`action: "get"` / `"set"`) to manage exclude glob rules.

## 3. Hard Security Boundaries (L0–L3)

- **L0 (Read-Only)**: Status, devices, snapshots, file path search, zero-disk verify/dry-run, GC preview.
- **L1 (Safe Operations)**: ADB backup, Companion sync, Wi-Fi ADB connect/restart, excludes, local/sandbox export.
- **L2 (Opt-In Personal Data)**: `droidshadow_query_personal_data` (`contacts`, `sms`, `call_logs`, `calendar`) is **disabled by default**. If `policy_denied` is returned, ask the user to explicitly enable the specific category under **Settings -> AI Agents**. SMS OTP codes are always masked.
- **L3 (Human-Only in Desktop UI)**: Vault unlock, snapshot deletion, destructive GC compaction, live `/sdcard` overwrite, and mTLS device revocation are intentionally never exposed to agents.

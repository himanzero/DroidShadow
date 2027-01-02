# Key Decisions Index

Living Architecture Decision Records (ADRs) for DroidShadow. Update or supersede entries in place so each file reflects current architectural truth.

| Module File | Current Scope | Last Reviewed |
| :--- | :--- | :--- |
| [storage_and_fastcdc.md](./storage_and_fastcdc.md) | Deterministic Gear-table FastCDC, BLAKE3, conditional Zstd, Argon2id + AES-256-GCM, 64 MiB `"DSCK"` packs, NDJSON index & pack GC | 2026-12-29 |
| [transport_and_adb.md](./transport_and_adb.md) | Framed USB `exec-out`, EOF-sentinel ADB scanning, wireless `adb pull` + reconnect recovery, wireless Companion LAN mTLS preference & failover, connect failure diagnostics & host key rotation detection, Smart Hybrid Wireless Sync (LAN mTLS + scoped Wi-Fi ADB) single-atomic-session design, strict hardware-serial `device_id` binding, layered baselines, SSE shutdown | 2027-01-02 |
| [android_non_root_scope.md](./android_non_root_scope.md) | Non-root `/sdcard` & `Android/data` boundaries, `ContentResolver` backup/restore, explicit 5G Messages (RCS) & OEM OTP notice | 2026-12-13 |
| [restore_drill_and_verify.md](./restore_drill_and_verify.md) | Zero-disk cryptographic verify, in-memory Markdown readability drill, sanitized `DRILL_REPORT.md`, Safe Sandbox `/sdcard/DroidShadow_TestRestore/` | 2026-12-13 |
| [web_ui_and_i18n.md](./web_ui_and_i18n.md) | Go `embed.FS` SPA, 4-workspace layout, 3-stage Connect Wizard, 10 Prism Dopamine palettes, 8 locales, sandboxed previews, macOS menu bar host | 2026-12-29 |
| [agent_mcp_and_cli.md](./agent_mcp_and_cli.md) | Pure-Go MCP server (loopback Streamable HTTP `/mcp` & stdio `droidshadow mcp`), 12 semantic tools, `runtime.json` daemon auto-discovery, `--json` CLI, L0–L3 privacy firewall & SMS OTP masking | 2027-01-02 |

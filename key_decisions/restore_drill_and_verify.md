# Key Decisions: Zero-Footprint Restore Drill, Vault Verify, and Safe File Sandbox

## Decision 1: Zero-Footprint In-Memory Dry-Run & Vault Verify Instead of Bundling an Android VM
- **Status**: Accepted
- **Context**: Users need high confidence that their encrypted backups can actually be decrypted and restored without risking their primary phone's active `/sdcard` files or personal databases. An initial proposal evaluated bundling an Android Virtual Machine (AVD/QEMU) inside DroidShadow for simulated full/partial restores.
- **Decision Outcome**:
  - Implement a **Zero-Footprint Restore Drill & Vault Verify** engine directly inside the single pure-Go binary:
    1. **Vault & Snapshot Integrity Verify (`repo.Verify`, `droidshadow verify`)**: Streams unique referenced chunks and file payloads through AES-256-GCM decryption, Zstd decompression, and BLAKE3 verification into `io.Discard` with zero disk writes.
    2. **In-Memory Personal Data Readability Drill (`repo.VerifyAndExtractStructuredMetrics`, `repo.RenderStructuredSampleMarkdown`)**: Decrypts and validates 100% of structured datasets (`contacts`, `sms`, `call_logs`, `calendar`, `installed_apps`, `device_info`) by streaming Markdown output to a byte counter (`countWriter`), while rendering bounded (~30-record) previews strictly on demand over loopback without caching plaintext message bodies or writing `.md` files to disk.
    3. **Read-Only Target Diff (`repo.DryRunLocalRestore`, `adb.DryRunRestoreToDevice`)**: Scans local folders or connected ADB devices using `size + BLAKE3` and `df -k` free-space checks without creating directories or writing files.
    4. **Sanitized Report (`DRILL_REPORT.md`)**: Caches and exports only aggregate verification counts, date spans, and diff metrics (zero message bodies, names, or phone numbers), cleared automatically on `vault/lock`, `vault/init`, `vault/unlock`, or `POST /api/v1/drill/clear`.
- **Alternatives Considered & Why Rejected**:
  - *Bundling QEMU / Android Emulator + System Images*: Adds 2–4 GB per platform/architecture, breaks DroidShadow's zero-dependency single-binary distribution, hits Hyper-V/KVM/HVF host virtualization conflicts, takes tens of minutes to push large `/sdcard` trees over ADB, and creates severe plaintext privacy residue in persistent `userdata-qemu.img` disks.
  - *Exporting plaintext personal data `.md` files into `/sdcard` test folders*: Leaves unencrypted sensitive SMS/contacts readable by third-party apps or forgotten on disk.
- **Consequences**:
  - Full-vault cryptographic verification works instantly across macOS, Linux, and Windows with zero external dependencies and zero plaintext-on-disk risk.
  - Android system `ContentProvider` write quirks (e.g., `RoleManager` temporary Default SMS App switching) remain verified through Companion's idempotent `ContentRestorer` and future opt-in external/CI AVD harness testing rather than bundling a VM in end-user releases.

## Decision 2: Confined File-Only Safe Sandbox Restore (`/sdcard/DroidShadow_TestRestore/`)
- **Status**: Accepted
- **Context**: Users who still want to verify live `adb push` behavior and `mtime` handling on a physical device should be able to test arbitrary files or folders without touching live `DCIM/`, `Documents/`, or `Download/` directories.
- **Decision Outcome**:
  - Provide a one-click **Safe Sandbox** preset targeting `/sdcard/DroidShadow_TestRestore/<short-snapshot-id>` in `RestoreModal`, optionally creating `.nomedia` (`write_nomedia`) to keep test media out of the system Gallery.
  - Provide a loopback-only `POST /api/v1/adb/cleanup-sandbox` endpoint guarded by `adb.ValidateSandboxPath` so `rm -rf` can only execute on strict child paths beneath `/sdcard/DroidShadow_TestRestore/`.
- **Alternatives Considered & Why Rejected**:
  - *Allowing arbitrary path deletion in cleanup*: Unacceptable risk of deleting user data via malformed input or traversal.
- **Consequences**: Zero-risk live ADB file push rehearsal with one-click cleanup and zero personal-data plaintext exposure on `/sdcard`.

# Key Decisions: Storage Engine, FastCDC, and Encryption

## Decision 1: Deterministic Gear-Table FastCDC (512 KiB / 1 MiB / 4 MiB)
- **Status**: Accepted
- **Context**: Incremental Android-to-PC backups handle large photo/video files, SQLite databases, and archive exports where insertions or small header modifications shift byte offsets. Both the Go PC server and the Kotlin Android companion app must compute identical chunk boundaries without sharing native C/C++ bindings.
- **Decision Outcome**:
  - Implement normalized FastCDC (`MinSize = 512 KiB`, `AvgSize = 1 MiB`, `MaxSize = 4 MiB`) using a 64-byte warmup window, tighter `maskS` (`avgBits + 1`) below `AvgSize`, and looser `maskL` (`avgBits - 1`) above `AvgSize`, inspecting the upper bits of `(fp << 1) + gearTable[b]`.
  - Derive the 256-entry 64-bit `gearTable` deterministically from `SHA-256("droidshadow-fastcdc-gear-v1:" + i)` (big-endian `uint64`) so Go and Kotlin produce byte-for-byte identical cut points.
- **Alternatives Considered & Why Rejected**:
  - *Fixed-size chunking*: Any prepended bytes invalidate all subsequent chunks.
  - *Rabin fingerprinting*: Higher CPU cost than Gear rolling hashes on mobile CPUs.
- **Consequences**: Minimal cross-language implementation footprint (~80 lines), high shift invariance (>98% chunk reuse in insertion benchmarks), and bounded `O(MaxSize)` buffer memory.

## Decision 2: BLAKE3 Content Addressing + Conditional Zstd + AES-256-GCM
- **Status**: Accepted
- **Context**: Chunks must be deduplicated globally, stored compactly without wasting CPU on incompressible media (HEIC/JPEG/MP4), and protected at rest against unauthorized access on desktop/NAS disks.
- **Decision Outcome**:
  - Use **BLAKE3** (256-bit hex ID) for chunk identity and whole-file integrity verification.
  - Compress each chunk with **Zstd** (`klauspost/compress`, pure Go) and store a 1-byte framing prefix (`0x00` raw, `0x01` zstd) inside the encrypted payload; fall back to raw whenever `len(compressed) >= len(raw)`.
  - Wrap a random 256-bit repository master key using **Argon2id** (`t=3, m=64 MiB, p=4`) + AES-256-GCM bound to `repo_id` via AAD (`keys/master.json`).
  - Encrypt every chunk (`AAD = "chunk:" + hash`) and every snapshot (`AAD = "snapshot:" + id`) with **AES-256-GCM** using fresh random 96-bit nonces.
- **Alternatives Considered & Why Rejected**:
  - *Unconditional compression*: Expands already-compressed photos/videos and wastes storage.
  - *CGo wrappers (libzstd / libsodium)*: Complicates cross-compilation for macOS, Windows, and Linux single-binary releases.
- **Consequences**: Zero-CGo pure Go build, zero ciphertext malleability or chunk-swapping across contexts, and automatic bypass of Zstd bloat on media files.

## Decision 3: Self-Describing Pack Files & Append-Only NDJSON Index
- **Status**: Accepted
- **Context**: Storing hundreds of thousands of individual chunk files degrades host filesystem performance (especially on macOS APFS and Windows NTFS) and leaks exact file/chunk sizes as separate inodes.
- **Decision Outcome**:
  - Pack sealed chunks sequentially into `data/pack-XXXXXXXX.pack` files rotated at `MaxPackSize` (default `64 MiB`), each prefixed with a 40-byte self-describing record header (`"DSCK"` magic + 32-byte raw BLAKE3 digest + 4-byte `uint32` big-endian `sealedLen`).
  - Maintain `index/chunks.idx` as an append-only NDJSON index mapping `chunk_id -> (pack_id, offset, sealed_len, raw_size, compressed)` with crash-resilient truncation of incomplete trailing lines on `LoadIndex`.
- **Alternatives Considered & Why Rejected**:
  - *One file per chunk*: Excessive inode overhead and filesystem metadata churn during large backups.
  - *SQLite/CGo index*: Adds CGo dependency; pure-Go NDJSON + in-memory map keeps MVP simple and fast while self-describing pack headers allow future index rebuilds directly from `data/*.pack`.
- **Consequences**: Fast concurrent reads via `SectionReader` (`pread`), deterministic sequential pack rotation, and clean pack compaction/GC (`repo.GC` / `droidshadow gc`).

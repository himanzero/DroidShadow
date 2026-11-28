package repo

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"droidshadow/server/internal/chunker"
	"droidshadow/server/internal/crypto"
)

func TestGCPruneCompactAndRestore(t *testing.T) {
	root := t.TempDir()
	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("gc-test-salt-16b"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	r, err := Init(root, "pw", &InitOptions{
		Chunker:     chunker.Config{MinSize: 2048, AvgSize: 4096, MaxSize: 8192},
		MaxPackSize: 64 * 1024,
		KDFParams:   &kdf,
	})
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	// Write snap1 with unique payload A + shared payload S.
	payloadA := bytes.Repeat([]byte("A-old-only-"), 2500)
	payloadS := bytes.Repeat([]byte("S-shared-"), 1500)
	resA, err := r.PutStream(bytes.NewReader(payloadA))
	if err != nil {
		t.Fatalf("PutStream A failed: %v", err)
	}
	resS, err := r.PutStream(bytes.NewReader(payloadS))
	if err != nil {
		t.Fatalf("PutStream S failed: %v", err)
	}

	snap1 := &Snapshot{
		ID:        "20261121T100000Z-aaaa1111",
		DeviceID:  "dev1",
		Source:    "adb",
		CreatedAt: time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC),
		Files: []FileEntry{
			{Path: "old.bin", Size: resA.TotalBytes, Chunks: resA.Chunks, ContentHash: resA.ContentHash},
			{Path: "shared.bin", Size: resS.TotalBytes, Chunks: resS.Chunks, ContentHash: resS.ContentHash},
		},
	}
	if err := r.WriteSnapshot(snap1); err != nil {
		t.Fatalf("WriteSnapshot 1 failed: %v", err)
	}

	// Write snap2 with shared payload S + structured payload + new payload B.
	payloadB := bytes.Repeat([]byte("B-keep-only-"), 1800)
	structuredPayload := []byte(`[{"id":"1","display_name":"Alice"}]`)
	resB, err := r.PutStream(bytes.NewReader(payloadB))
	if err != nil {
		t.Fatalf("PutStream B failed: %v", err)
	}
	resStruct, err := r.PutStream(bytes.NewReader(structuredPayload))
	if err != nil {
		t.Fatalf("PutStream struct failed: %v", err)
	}

	snap2 := &Snapshot{
		ID:        "20261121T110000Z-bbbb2222",
		DeviceID:  "dev1",
		Source:    "adb",
		CreatedAt: time.Date(2026, 11, 21, 11, 0, 0, 0, time.UTC),
		Files: []FileEntry{
			{Path: "shared.bin", Size: resS.TotalBytes, Chunks: resS.Chunks, ContentHash: resS.ContentHash},
			{Path: "new.bin", Size: resB.TotalBytes, Chunks: resB.Chunks, ContentHash: resB.ContentHash},
		},
		Structured: map[string]BlobRef{
			"contacts": {Name: "contacts", Size: resStruct.TotalBytes, Chunks: resStruct.Chunks, ContentHash: resStruct.ContentHash},
		},
	}
	if err := r.WriteSnapshot(snap2); err != nil {
		t.Fatalf("WriteSnapshot 2 failed: %v", err)
	}

	// 1. Dry-run GC keeping only 1 snapshot should report snap1 pruned & chunks removed, without deleting snap1.
	dryRep, err := r.GC(GCOptions{KeepLast: 1, DryRun: true})
	if err != nil {
		t.Fatalf("DryRun GC failed: %v", err)
	}
	if len(dryRep.PrunedSnapshots) != 1 || dryRep.PrunedSnapshots[0] != snap1.ID {
		t.Fatalf("expected dry-run to prune %s, got %+v", snap1.ID, dryRep.PrunedSnapshots)
	}
	if dryRep.RemovedChunks == 0 || dryRep.ReclaimedBytes <= 0 {
		t.Fatalf("expected dry-run to report reclaimable chunks/bytes, got %+v", dryRep)
	}
	if _, err := r.GetSnapshot(snap1.ID); err != nil {
		t.Fatalf("dry-run should not delete snap1: %v", err)
	}

	// 2. Real GC keeping last 1 snapshot.
	rep, err := r.GC(GCOptions{KeepLast: 1})
	if err != nil {
		t.Fatalf("GC failed: %v", err)
	}
	if len(rep.PrunedSnapshots) != 1 || rep.TotalSnapshots != 1 || rep.RemovedChunks == 0 {
		t.Fatalf("unexpected GC report: %+v", rep)
	}
	if _, err := r.GetSnapshot(snap1.ID); !errors.Is(err, ErrSnapshotNotFound) {
		t.Fatalf("expected snap1 deleted, got err=%v", err)
	}
	if r.ChunkCount() != rep.LiveChunks {
		t.Fatalf("index count mismatch: got %d want %d", r.ChunkCount(), rep.LiveChunks)
	}

	// 3. Reopen repository from disk and verify snap2 files & structured data restore byte-for-byte.
	if err := r.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	r2, err := Open(root, "pw")
	if err != nil {
		t.Fatalf("Open after GC failed: %v", err)
	}
	defer r2.Close()

	restoreDir := t.TempDir()
	if err := RestoreSnapshot(r2, snap2.ID, restoreDir); err != nil {
		t.Fatalf("RestoreSnapshot after GC failed: %v", err)
	}
	gotS, err := os.ReadFile(filepath.Join(restoreDir, "shared.bin"))
	if err != nil || !bytes.Equal(gotS, payloadS) {
		t.Fatalf("shared.bin mismatch after GC: err=%v", err)
	}
	gotB, err := os.ReadFile(filepath.Join(restoreDir, "new.bin"))
	if err != nil || !bytes.Equal(gotB, payloadB) {
		t.Fatalf("new.bin mismatch after GC: err=%v", err)
	}

	var structBuf bytes.Buffer
	if err := r2.ReadChunksTo(snap2.Structured["contacts"].Chunks, snap2.Structured["contacts"].ContentHash, &structBuf); err != nil {
		t.Fatalf("ReadChunksTo structured after GC failed: %v", err)
	}
	if !bytes.Equal(structBuf.Bytes(), structuredPayload) {
		t.Fatalf("structured contacts mismatch after GC")
	}

	// 4. Verify writing new chunks after GC still works cleanly.
	payloadC := []byte("post-gc-write-test")
	resC, err := r2.PutStream(bytes.NewReader(payloadC))
	if err != nil {
		t.Fatalf("PutStream post-GC failed: %v", err)
	}
	var cBuf bytes.Buffer
	if err := r2.ReadChunksTo(resC.Chunks, resC.ContentHash, &cBuf); err != nil || !bytes.Equal(cBuf.Bytes(), payloadC) {
		t.Fatalf("read back post-GC write failed: err=%v", err)
	}
}

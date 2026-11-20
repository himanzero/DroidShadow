package repo

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"driodshadow/server/internal/chunker"
	"driodshadow/server/internal/crypto"
)

func fastTestOpts(maxPackSize int64) *InitOptions {
	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("test-salt-123456"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	return &InitOptions{
		Chunker:     chunker.Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768},
		MaxPackSize: maxPackSize,
		KDFParams:   &kdf,
	}
}

func TestInitOpenAndWrongPassword(t *testing.T) {
	root := t.TempDir()

	r, err := Init(root, "secret-pass", fastTestOpts(0))
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	repoID := r.RepoID()
	if err := r.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Duplicate init must fail.
	if _, err := Init(root, "secret-pass", fastTestOpts(0)); !errors.Is(err, ErrRepoExists) {
		t.Fatalf("expected ErrRepoExists, got: %v", err)
	}

	// Wrong password must fail.
	if _, err := Open(root, "bad-pass"); !errors.Is(err, crypto.ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed on wrong password, got: %v", err)
	}

	r2, err := Open(root, "secret-pass")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer r2.Close()

	if r2.RepoID() != repoID {
		t.Fatalf("repo ID mismatch: got %s, want %s", r2.RepoID(), repoID)
	}
}

func TestPutGetChunkDedupAndPackRotation(t *testing.T) {
	root := t.TempDir()
	r, err := Init(root, "pw", fastTestOpts(32*1024))
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	// 1. Compressible payload (repeated bytes) and incompressible payload (random bytes).
	comp := bytes.Repeat([]byte("A"), 20*1024)
	incomp := makeRandomBytes(20*1024, 101)

	stored, _, err := r.PutChunk("", comp)
	if err != nil || !stored {
		t.Fatalf("PutChunk compressible failed: stored=%v err=%v", stored, err)
	}
	// Deduplicate identical chunk.
	storedAgain, _, err := r.PutChunk("", comp)
	if err != nil || storedAgain {
		t.Fatalf("expected deduplication for duplicate chunk: stored=%v err=%v", storedAgain, err)
	}

	// Store additional random chunks to force pack rotation (> 32 KiB).
	var ids []string
	for i := 0; i < 4; i++ {
		payload := makeRandomBytes(15*1024, int64(200+i))
		if i == 0 {
			payload = incomp
		}
		st, _, err := r.PutChunk("", payload)
		if err != nil || !st {
			t.Fatalf("PutChunk %d failed: stored=%v err=%v", i, st, err)
		}
		sum := mustStreamHash(t, r, payload)
		ids = append(ids, sum)
	}
	_ = ids

	if err := r.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Verify multiple pack files were rotated in data/.
	packs, err := filepath.Glob(filepath.Join(root, "data", "pack-*.pack"))
	if err != nil {
		t.Fatalf("Glob packs failed: %v", err)
	}
	if len(packs) < 2 {
		t.Fatalf("expected >= 2 rotated packs, got %d", len(packs))
	}

	// Re-open and verify retrieval + content match.
	r2, err := Open(root, "pw")
	if err != nil {
		t.Fatalf("re-Open failed: %v", err)
	}
	defer r2.Close()

	// Verify index lookup & GetChunk via PutStream hash.
	res, err := r2.PutStream(bytes.NewReader(comp))
	if err != nil || len(res.Chunks) != 1 {
		t.Fatalf("PutStream comp failed: %+v err=%v", res, err)
	}
	gotComp, err := r2.GetChunk(res.Chunks[0])
	if err != nil || !bytes.Equal(gotComp, comp) {
		t.Fatalf("GetChunk comp mismatch: err=%v len=%d", err, len(gotComp))
	}
}

func TestBackupDirIncrementalAndRestore(t *testing.T) {
	repoRoot := t.TempDir()
	srcDir := t.TempDir()
	restoreDir := t.TempDir()

	r, err := Init(repoRoot, "backup-pass", fastTestOpts(1024*1024))
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer r.Close()

	// Create sample files (including a nested subdir and a 256 KiB random file).
	largeData := makeRandomBytes(256*1024, 55)
	writeTestFile(t, filepath.Join(srcDir, "DCIM", "Camera", "photo.bin"), largeData)
	writeTestFile(t, filepath.Join(srcDir, "Documents", "notes.txt"), []byte("hello Find X6 Pro"))

	// 1. Full backup.
	snap1, err := BackupDir(r, srcDir, "find-x6-pro", "")
	if err != nil {
		t.Fatalf("BackupDir #1 failed: %v", err)
	}
	if snap1.Stats.TotalFiles != 2 || snap1.Stats.ChangedFiles != 2 || snap1.Stats.UnchangedFiles != 0 {
		t.Fatalf("unexpected snap1 stats: %+v", snap1.Stats)
	}

	// 2. Second identical backup -> 100% unchanged, 0 new chunks, 0 uploaded bytes.
	snap2, err := BackupDir(r, srcDir, "find-x6-pro", snap1.ID)
	if err != nil {
		t.Fatalf("BackupDir #2 failed: %v", err)
	}
	if snap2.Stats.UnchangedFiles != snap2.Stats.TotalFiles || snap2.Stats.NewChunks != 0 || snap2.Stats.UploadedBytes != 0 {
		t.Fatalf("expected 0 uploads on identical backup, got: %+v", snap2.Stats)
	}

	// 3. Modify 100 bytes near the start of the 256 KiB file and ensure mtime changes.
	modified := make([]byte, len(largeData))
	copy(modified, largeData)
	for i := 0; i < 100; i++ {
		modified[1000+i] ^= 0xFF
	}
	photoPath := filepath.Join(srcDir, "DCIM", "Camera", "photo.bin")
	writeTestFile(t, photoPath, modified)
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(photoPath, future, future); err != nil {
		t.Fatalf("Chtimes failed: %v", err)
	}

	snap3, err := BackupDir(r, srcDir, "find-x6-pro", "latest")
	if err != nil {
		t.Fatalf("BackupDir #3 failed: %v", err)
	}
	if snap3.ParentID != snap2.ID {
		t.Fatalf("expected parent %s, got %s", snap2.ID, snap3.ParentID)
	}
	if snap3.Stats.ChangedFiles != 1 || snap3.Stats.UnchangedFiles != 1 {
		t.Fatalf("unexpected changed/unchanged counts: %+v", snap3.Stats)
	}
	if snap3.Stats.ReusedChunks == 0 || snap3.Stats.DedupSavedBytes <= 0 {
		t.Fatalf("expected chunk reuse and dedup savings, got: %+v", snap3.Stats)
	}

	// Restore snap1 and snap3 to separate directories and verify byte-for-byte accuracy.
	restore1 := filepath.Join(restoreDir, "snap1")
	if err := RestoreSnapshot(r, snap1.ID, restore1); err != nil {
		t.Fatalf("RestoreSnapshot snap1 failed: %v", err)
	}
	got1, err := os.ReadFile(filepath.Join(restore1, "DCIM", "Camera", "photo.bin"))
	if err != nil || !bytes.Equal(got1, largeData) {
		t.Fatalf("restored snap1 photo.bin mismatch: err=%v", err)
	}

	restore3 := filepath.Join(restoreDir, "snap3")
	if err := RestoreSnapshot(r, "latest", restore3); err != nil {
		t.Fatalf("RestoreSnapshot latest failed: %v", err)
	}
	got3, err := os.ReadFile(filepath.Join(restore3, "DCIM", "Camera", "photo.bin"))
	if err != nil || !bytes.Equal(got3, modified) {
		t.Fatalf("restored snap3 photo.bin mismatch: err=%v", err)
	}
	gotNote, err := os.ReadFile(filepath.Join(restore3, "Documents", "notes.txt"))
	if err != nil || string(gotNote) != "hello Find X6 Pro" {
		t.Fatalf("restored notes.txt mismatch: %q err=%v", string(gotNote), err)
	}
}

func TestRestoreRejectsPathTraversal(t *testing.T) {
	root := t.TempDir()
	r, err := Init(root, "pw", fastTestOpts(0))
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer r.Close()

	res, err := r.PutStream(bytes.NewReader([]byte("evil")))
	if err != nil {
		t.Fatalf("PutStream failed: %v", err)
	}

	badPaths := []string{
		"../escape.txt",
		"sub/../../escape.txt",
		"/etc/passwd",
		`..\escape.txt`,
	}

	for i, bad := range badPaths {
		snap := &Snapshot{
			ID:        fmt.Sprintf("bad-snap-%d", i),
			DeviceID:  "dev",
			Source:    "test",
			CreatedAt: time.Now().UTC(),
			Files: []FileEntry{
				{
					Path:        bad,
					Size:        4,
					Chunks:      res.Chunks,
					ContentHash: res.ContentHash,
				},
			},
		}
		if err := r.WriteSnapshot(snap); err != nil {
			t.Fatalf("WriteSnapshot failed: %v", err)
		}
		dest := filepath.Join(t.TempDir(), "out")
		if err := RestoreSnapshot(r, snap.ID, dest); err == nil {
			t.Fatalf("expected error restoring unsafe path %q, got nil", bad)
		}
	}
}

func TestConcurrentPutAndGetChunks(t *testing.T) {
	root := t.TempDir()
	r, err := Init(root, "pw", fastTestOpts(32*1024))
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer r.Close()

	const workers = 8
	const perWorker = 10

	type item struct {
		data        []byte
		chunks      []string
		contentHash string
	}
	items := make([][]item, workers)
	for w := 0; w < workers; w++ {
		items[w] = make([]item, perWorker)
		for j := 0; j < perWorker; j++ {
			// Share half the payloads across workers to exercise dedup locking.
			seed := int64(j % 5)
			if j >= 5 {
				seed = int64(w*100 + j)
			}
			d := makeRandomBytes(10*1024, seed)
			items[w][j] = item{data: d}
		}
	}

	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				res, err := r.PutStream(bytes.NewReader(items[w][j].data))
				if err != nil {
					errs <- err
					return
				}
				items[w][j].chunks = res.Chunks
				items[w][j].contentHash = res.ContentHash
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent PutStream error: %v", err)
	}

	var readWG sync.WaitGroup
	readErrs := make(chan error, workers*perWorker)
	for w := 0; w < workers; w++ {
		readWG.Add(1)
		go func(w int) {
			defer readWG.Done()
			for j := 0; j < perWorker; j++ {
				var buf bytes.Buffer
				if err := r.ReadChunksTo(items[w][j].chunks, items[w][j].contentHash, &buf); err != nil {
					readErrs <- err
					return
				}
				if !bytes.Equal(buf.Bytes(), items[w][j].data) {
					readErrs <- fmt.Errorf("data mismatch for worker %d item %d", w, j)
					return
				}
			}
		}(w)
	}
	readWG.Wait()
	close(readErrs)
	for err := range readErrs {
		t.Fatalf("concurrent GetChunk error: %v", err)
	}
}

func makeRandomBytes(size int, seed int64) []byte {
	rng := rand.New(rand.NewSource(seed))
	b := make([]byte, size)
	_, _ = rng.Read(b)
	return b
}

func writeTestFile(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
}

func mustStreamHash(t *testing.T, r *Repo, b []byte) string {
	t.Helper()
	res, err := r.PutStream(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("PutStream failed: %v", err)
	}
	return res.ContentHash
}

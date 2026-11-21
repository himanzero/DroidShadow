package repo

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"driodshadow/server/internal/chunker"
	"driodshadow/server/internal/crypto"
)

func setupRestoreTestRepo(t *testing.T) (*Repo, *Snapshot, map[string][]byte) {
	t.Helper()
	root := t.TempDir()
	kdf := crypto.KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("restore-salt-16b"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    crypto.MasterKeySize,
	}
	r, err := Init(root, "pw", &InitOptions{
		Chunker:     chunker.Config{MinSize: 2048, AvgSize: 4096, MaxSize: 8192},
		MaxPackSize: 128 * 1024,
		KDFParams:   &kdf,
	})
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })

	srcDir := t.TempDir()
	contents := map[string][]byte{
		"DCIM/Camera/img1.jpg": []byte("jpeg-bytes-1"),
		"DCIM/Camera/img2.jpg": []byte("jpeg-bytes-2"),
		"Documents/notes.txt":  []byte("hello driodshadow"),
	}
	for rel, data := range contents {
		full := filepath.Join(srcDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir failed: %v", err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatalf("write failed: %v", err)
		}
	}
	snap, err := BackupDir(r, srcDir, "dev1", "")
	if err != nil {
		t.Fatalf("BackupDir failed: %v", err)
	}
	return r, snap, contents
}

func TestSelectSnapshotEntriesAndValidation(t *testing.T) {
	_, snap, _ := setupRestoreTestRepo(t)

	all, err := SelectSnapshotEntries(snap, nil)
	if err != nil || len(all) != 3 {
		t.Fatalf("expected all 3 entries, got %d err=%v", len(all), err)
	}

	dcim, err := SelectSnapshotEntries(snap, []string{"DCIM/"})
	if err != nil || len(dcim) != 2 {
		t.Fatalf("expected 2 DCIM entries, got %d err=%v", len(dcim), err)
	}

	exactAndDir, err := SelectSnapshotEntries(snap, []string{"DCIM/Camera/img1.jpg", "DCIM", "Documents/notes.txt"})
	if err != nil || len(exactAndDir) != 3 {
		t.Fatalf("expected deduplicated 3 entries, got %d err=%v", len(exactAndDir), err)
	}

	if _, err := SelectSnapshotEntries(snap, []string{"../etc/passwd"}); err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
}

func TestRestoreWithOptionsSkipOverwriteAndCancel(t *testing.T) {
	r, snap, contents := setupRestoreTestRepo(t)
	dest := t.TempDir()

	// Pre-populate img1.jpg with local content to verify skip vs overwrite.
	existingPath := filepath.Join(dest, "DCIM", "Camera", "img1.jpg")
	if err := os.MkdirAll(filepath.Dir(existingPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(existingPath, []byte("keep-existing"), 0o644); err != nil {
		t.Fatalf("write existing failed: %v", err)
	}

	var progressCalls int
	resSkip, err := RestoreWithOptions(context.Background(), r, RestoreOptions{
		SnapshotID: snap.ID,
		DestDir:    dest,
		Paths:      []string{"DCIM"},
		Conflict:   "skip",
		Progress: func(p RestoreProgress) {
			progressCalls++
		},
	})
	if err != nil {
		t.Fatalf("RestoreWithOptions skip failed: %v", err)
	}
	if resSkip.RestoredFiles != 1 || resSkip.SkippedFiles != 1 || progressCalls != 2 {
		t.Fatalf("unexpected skip result: %+v progress=%d", resSkip, progressCalls)
	}
	gotExisting, _ := os.ReadFile(existingPath)
	if string(gotExisting) != "keep-existing" {
		t.Fatalf("expected skip to preserve existing file, got %q", string(gotExisting))
	}
	if _, err := os.Stat(filepath.Join(dest, "Documents", "notes.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected unselected Documents/notes.txt not to be restored")
	}

	// Overwrite mode replaces img1.jpg.
	resOverwrite, err := RestoreWithOptions(context.Background(), r, RestoreOptions{
		SnapshotID: snap.ID,
		DestDir:    dest,
		Paths:      []string{"DCIM/Camera/img1.jpg"},
		Conflict:   "overwrite",
	})
	if err != nil {
		t.Fatalf("RestoreWithOptions overwrite failed: %v", err)
	}
	if resOverwrite.RestoredFiles != 1 || resOverwrite.SkippedFiles != 0 {
		t.Fatalf("unexpected overwrite result: %+v", resOverwrite)
	}
	gotOverwritten, _ := os.ReadFile(existingPath)
	if !bytes.Equal(gotOverwritten, contents["DCIM/Camera/img1.jpg"]) {
		t.Fatalf("expected overwritten img1.jpg, got %q", string(gotOverwritten))
	}

	// Canceled context stops cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RestoreWithOptions(ctx, r, RestoreOptions{
		SnapshotID: snap.ID,
		DestDir:    t.TempDir(),
		Conflict:   "overwrite",
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestWriteZipArchive(t *testing.T) {
	r, snap, contents := setupRestoreTestRepo(t)
	var buf bytes.Buffer
	if err := WriteZipArchive(context.Background(), r, snap.ID, []string{"DCIM/Camera/img2.jpg", "Documents"}, &buf); err != nil {
		t.Fatalf("WriteZipArchive failed: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader failed: %v", err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("expected 2 entries in zip, got %d", len(zr.File))
	}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("zip entry open %s: %v", f.Name, err)
		}
		got, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("zip entry read %s: %v", f.Name, err)
		}
		want, ok := contents[f.Name]
		if !ok || !bytes.Equal(got, want) {
			t.Fatalf("zip entry %s mismatch: ok=%v got=%q", f.Name, ok, string(got))
		}
		if f.Modified.Before(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)) {
			t.Fatalf("expected non-zero modified timestamp on %s", f.Name)
		}
	}
}

func TestRestoreWithOptionsHashDedup(t *testing.T) {
	r, snap, contents := setupRestoreTestRepo(t)
	dest := t.TempDir()

	// Pre-create img1.jpg with IDENTICAL bytes, and img2.jpg with DIFFERENT bytes of the EXACT SAME SIZE.
	img1Path := filepath.Join(dest, "DCIM", "Camera", "img1.jpg")
	img2Path := filepath.Join(dest, "DCIM", "Camera", "img2.jpg")
	if err := os.MkdirAll(filepath.Dir(img1Path), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(img1Path, contents["DCIM/Camera/img1.jpg"], 0o644); err != nil {
		t.Fatalf("write img1 failed: %v", err)
	}
	sameLenModified := bytes.Repeat([]byte("X"), len(contents["DCIM/Camera/img2.jpg"]))
	if err := os.WriteFile(img2Path, sameLenModified, 0o644); err != nil {
		t.Fatalf("write img2 failed: %v", err)
	}

	// 1. Skip mode silently skips identical img1.jpg and records a warning for content-different img2.jpg.
	resSkip, err := RestoreWithOptions(context.Background(), r, RestoreOptions{
		SnapshotID: snap.ID,
		DestDir:    dest,
		Paths:      []string{"DCIM"},
		Conflict:   "skip",
	})
	if err != nil {
		t.Fatalf("RestoreWithOptions skip failed: %v", err)
	}
	if resSkip.RestoredFiles != 0 || resSkip.SkippedFiles != 2 || len(resSkip.Warnings) != 1 {
		t.Fatalf("unexpected skip hash dedup result: %+v", resSkip)
	}

	// 2. Overwrite mode skips identical img1.jpg without re-writing, and overwrites same-size modified img2.jpg.
	resOver, err := RestoreWithOptions(context.Background(), r, RestoreOptions{
		SnapshotID: snap.ID,
		DestDir:    dest,
		Paths:      []string{"DCIM"},
		Conflict:   "overwrite",
	})
	if err != nil {
		t.Fatalf("RestoreWithOptions overwrite failed: %v", err)
	}
	if resOver.RestoredFiles != 1 || resOver.SkippedFiles != 1 || len(resOver.Warnings) != 0 {
		t.Fatalf("unexpected overwrite hash dedup result: %+v", resOver)
	}
	got2, _ := os.ReadFile(img2Path)
	if !bytes.Equal(got2, contents["DCIM/Camera/img2.jpg"]) {
		t.Fatalf("expected img2.jpg to be overwritten, got %q", string(got2))
	}
}

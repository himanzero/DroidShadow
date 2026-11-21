package repo

import (
	"archive/zip"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"lukechampine.com/blake3"
)

// RestoreProgress reports per-file progress during local or ADB snapshot restoration.
type RestoreProgress struct {
	Current int    `json:"current"`
	Total   int    `json:"total"`
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
	Skipped bool   `json:"skipped"`
}

// RestoreOptions configures selective or full snapshot restoration to a local directory.
type RestoreOptions struct {
	SnapshotID string
	DestDir    string
	Paths      []string
	Conflict   string // "skip" (default) or "overwrite"
	Progress   func(RestoreProgress)
}

// RestoreResult summarizes the outcome of a snapshot restoration job.
type RestoreResult struct {
	SnapshotID    string   `json:"snapshot_id"`
	DestDir       string   `json:"dest_dir"`
	RestoredFiles int      `json:"restored_files"`
	SkippedFiles  int      `json:"skipped_files"`
	RestoredBytes int64    `json:"restored_bytes"`
	Warnings      []string `json:"warnings,omitempty"`
}

// SelectSnapshotEntries filters snap.Files by exact file or folder-prefix matches.
// When paths is empty, a copy of all files in snap is returned.
func SelectSnapshotEntries(snap *Snapshot, paths []string) ([]FileEntry, error) {
	if snap == nil {
		return nil, errors.New("repo: nil snapshot")
	}
	if len(paths) == 0 {
		out := make([]FileEntry, len(snap.Files))
		copy(out, snap.Files)
		return out, nil
	}

	normalized := make([]string, 0, len(paths))
	for _, p := range paths {
		trimmed := strings.TrimSuffix(strings.TrimSpace(p), "/")
		if trimmed == "" {
			continue
		}
		clean, err := ValidateRelPath(trimmed)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, clean)
	}
	if len(normalized) == 0 {
		out := make([]FileEntry, len(snap.Files))
		copy(out, snap.Files)
		return out, nil
	}

	seen := make(map[string]struct{})
	selected := make([]FileEntry, 0)
	for _, entry := range snap.Files {
		matched := false
		for _, sel := range normalized {
			if entry.Path == sel || strings.HasPrefix(entry.Path, sel+"/") {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if _, dup := seen[entry.Path]; dup {
			continue
		}
		seen[entry.Path] = struct{}{}
		selected = append(selected, entry)
	}

	sort.Slice(selected, func(i, j int) bool {
		return selected[i].Path < selected[j].Path
	})
	return selected, nil
}

// RestoreWithOptions decrypts and restores all or selected snapshot entries into opts.DestDir.
func RestoreWithOptions(ctx context.Context, r *Repo, opts RestoreOptions) (*RestoreResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return nil, errors.New("repo: nil repository")
	}
	if strings.TrimSpace(opts.DestDir) == "" {
		return nil, errors.New("repo: dest_dir is required")
	}
	conflict := strings.ToLower(strings.TrimSpace(opts.Conflict))
	if conflict == "" {
		conflict = "skip"
	}
	if conflict != "skip" && conflict != "overwrite" {
		return nil, fmt.Errorf("repo: invalid conflict policy %q (want skip or overwrite)", opts.Conflict)
	}

	snap, err := r.GetSnapshot(opts.SnapshotID)
	if err != nil {
		return nil, err
	}
	entries, err := SelectSnapshotEntries(snap, opts.Paths)
	if err != nil {
		return nil, err
	}

	destRoot := filepath.Clean(opts.DestDir)
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return nil, fmt.Errorf("repo: create restore dir: %w", err)
	}

	res := &RestoreResult{
		SnapshotID: snap.ID,
		DestDir:    destRoot,
	}
	total := len(entries)

	for i, entry := range entries {
		if err := ctx.Err(); err != nil {
			return res, err
		}

		target, err := safeJoin(destRoot, entry.Path)
		if err != nil {
			return res, err
		}

		if fi, statErr := os.Stat(target); statErr == nil && !fi.IsDir() {
			identical := fileMatchesContentHash(target, entry.Size, entry.ContentHash)
			if identical {
				res.SkippedFiles++
				if opts.Progress != nil {
					opts.Progress(RestoreProgress{
						Current: i + 1,
						Total:   total,
						Path:    entry.Path,
						Bytes:   entry.Size,
						Skipped: true,
					})
				}
				continue
			}
			if conflict == "skip" {
				res.SkippedFiles++
				res.Warnings = append(res.Warnings, fmt.Sprintf("skipped modified local file %s (content differs)", entry.Path))
				if opts.Progress != nil {
					opts.Progress(RestoreProgress{
						Current: i + 1,
						Total:   total,
						Path:    entry.Path,
						Bytes:   entry.Size,
						Skipped: true,
					})
				}
				continue
			}
		}

		parentDir := filepath.Dir(target)
		if err := os.MkdirAll(parentDir, 0o755); err != nil {
			return res, fmt.Errorf("repo: mkdir for %s: %w", entry.Path, err)
		}

		tmp, err := os.CreateTemp(parentDir, ".ds-restore-*")
		if err != nil {
			return res, fmt.Errorf("repo: create temp file for %s: %w", entry.Path, err)
		}
		tmpPath := tmp.Name()
		readErr := r.ReadFileTo(entry, tmp)
		closeErr := tmp.Close()
		if readErr != nil {
			_ = os.Remove(tmpPath)
			return res, readErr
		}
		if closeErr != nil {
			_ = os.Remove(tmpPath)
			return res, closeErr
		}

		mode := fs.FileMode(0o644)
		if entry.Mode != "" {
			if perm, parseErr := strconv.ParseUint(entry.Mode, 8, 32); parseErr == nil {
				mode = fs.FileMode(perm)
			}
		}
		_ = os.Chmod(tmpPath, mode)
		if entry.MtimeNs > 0 {
			mtime := time.Unix(0, entry.MtimeNs)
			_ = os.Chtimes(tmpPath, mtime, mtime)
		}

		if err := os.Rename(tmpPath, target); err != nil {
			_ = os.Remove(tmpPath)
			return res, fmt.Errorf("repo: finalize %s: %w", target, err)
		}

		res.RestoredFiles++
		res.RestoredBytes += entry.Size
		if opts.Progress != nil {
			opts.Progress(RestoreProgress{
				Current: i + 1,
				Total:   total,
				Path:    entry.Path,
				Bytes:   entry.Size,
				Skipped: false,
			})
		}
	}

	return res, nil
}

// WriteZipArchive streams selected snapshot entries into w as a standard ZIP archive
// without creating temporary files on disk.
func WriteZipArchive(ctx context.Context, r *Repo, snapshotID string, paths []string, w io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return errors.New("repo: nil repository")
	}

	snap, err := r.GetSnapshot(snapshotID)
	if err != nil {
		return err
	}
	entries, err := SelectSnapshotEntries(snap, paths)
	if err != nil {
		return err
	}

	zw := zip.NewWriter(w)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			_ = zw.Close()
			return err
		}

		cleanPath, err := ValidateRelPath(entry.Path)
		if err != nil {
			_ = zw.Close()
			return err
		}

		hdr := &zip.FileHeader{
			Name:   cleanPath,
			Method: zip.Deflate,
		}
		if entry.MtimeNs > 0 {
			hdr.Modified = time.Unix(0, entry.MtimeNs)
		} else {
			hdr.Modified = snap.CreatedAt
		}

		fw, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return fmt.Errorf("repo: create zip entry %s: %w", cleanPath, err)
		}
		if err := r.ReadFileTo(entry, fw); err != nil {
			_ = zw.Close()
			return err
		}
	}
	return zw.Close()
}

func fileMatchesContentHash(filePath string, expectedSize int64, expectedHash string) bool {
	trimmed := strings.TrimSpace(expectedHash)
	if trimmed == "" {
		return false
	}
	fi, err := os.Stat(filePath)
	if err != nil || fi.IsDir() || fi.Size() != expectedSize {
		return false
	}
	f, err := os.Open(filePath)
	if err != nil {
		return false
	}
	defer f.Close()

	hasher := blake3.New(32, nil)
	if _, err := io.Copy(hasher, f); err != nil {
		return false
	}
	return strings.EqualFold(hex.EncodeToString(hasher.Sum(nil)), trimmed)
}

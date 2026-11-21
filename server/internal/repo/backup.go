package repo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// BackupDir walks srcDir and creates an encrypted incremental snapshot in r.
// If parentID is non-empty (e.g. "latest" or a snapshot ID), unchanged files matching
// size and mtime_ns are reused without re-reading file contents.
func BackupDir(r *Repo, srcDir, deviceID, parentID string) (*Snapshot, error) {
	start := time.Now()

	srcRoot := filepath.Clean(srcDir)
	info, err := os.Stat(srcRoot)
	if err != nil {
		return nil, fmt.Errorf("repo: stat source dir: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("repo: source %s is not a directory", srcRoot)
	}

	if deviceID == "" {
		deviceID = "local"
	}

	var resolvedParentID string
	baseline := make(map[string]FileEntry)
	if parentID != "" {
		parentSnap, err := r.GetSnapshot(parentID)
		if err != nil {
			if !(parentID == "latest" && errors.Is(err, ErrSnapshotNotFound)) {
				return nil, err
			}
		} else {
			resolvedParentID = parentSnap.ID
			for _, f := range parentSnap.Files {
				baseline[f.Path] = f
			}
		}
	}

	var files []FileEntry
	var stats SnapshotStats

	err = filepath.WalkDir(srcRoot, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if fullPath == srcRoot {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}

		rel, err := filepath.Rel(srcRoot, fullPath)
		if err != nil {
			return err
		}
		normPath := filepath.ToSlash(rel)

		fi, err := d.Info()
		if err != nil {
			return err
		}
		size := fi.Size()
		mtimeNs := fi.ModTime().UnixNano()
		mode := fmt.Sprintf("%04o", fi.Mode().Perm())

		stats.TotalFiles++
		stats.TotalBytes += size

		if prev, ok := baseline[normPath]; ok && prev.Size == size && prev.MtimeNs == mtimeNs {
			prev.Mode = mode
			files = append(files, prev)
			stats.UnchangedFiles++
			stats.ReusedChunks += len(prev.Chunks)
			return nil
		}

		f, err := os.Open(fullPath)
		if err != nil {
			return fmt.Errorf("repo: open %s: %w", fullPath, err)
		}
		streamRes, putErr := r.PutStream(f)
		closeErr := f.Close()
		if putErr != nil {
			return putErr
		}
		if closeErr != nil {
			return closeErr
		}

		files = append(files, FileEntry{
			Path:        normPath,
			Size:        size,
			MtimeNs:     mtimeNs,
			Mode:        mode,
			Chunks:      streamRes.Chunks,
			ContentHash: streamRes.ContentHash,
		})
		stats.ChangedFiles++
		stats.NewChunks += streamRes.NewChunks
		stats.ReusedChunks += streamRes.ReusedChunks
		stats.UploadedBytes += streamRes.UploadedBytes
		stats.StoredBytes += streamRes.StoredBytes
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})

	if stats.TotalBytes >= stats.UploadedBytes {
		stats.DedupSavedBytes = stats.TotalBytes - stats.UploadedBytes
	}
	stats.DurationMs = time.Since(start).Milliseconds()

	snap := &Snapshot{
		ParentID:  resolvedParentID,
		DeviceID:  deviceID,
		Source:    "local-dir",
		CreatedAt: time.Now().UTC(),
		Files:     files,
		Stats:     stats,
	}
	if err := r.WriteSnapshot(snap); err != nil {
		return nil, err
	}
	return snap, nil
}

// RestoreSnapshot writes all files from snapshotID into destDir, enforcing strict path safety.
func RestoreSnapshot(r *Repo, snapshotID, destDir string) error {
	_, err := RestoreWithOptions(context.Background(), r, RestoreOptions{
		SnapshotID: snapshotID,
		DestDir:    destDir,
		Conflict:   "overwrite",
	})
	return err
}

// ValidateRelPath cleans and validates a slash-separated relative file path against traversal.
func ValidateRelPath(relSlashPath string) (string, error) {
	if relSlashPath == "" || strings.ContainsRune(relSlashPath, '\x00') {
		return "", fmt.Errorf("repo: invalid entry path %q", relSlashPath)
	}
	if strings.HasPrefix(relSlashPath, "/") || strings.HasPrefix(relSlashPath, `\`) || filepath.IsAbs(relSlashPath) {
		return "", fmt.Errorf("repo: unsafe absolute path %q", relSlashPath)
	}

	// Reject any literal ".." segment before cleaning as well as after.
	for _, seg := range strings.Split(strings.ReplaceAll(relSlashPath, `\`, "/"), "/") {
		if seg == ".." {
			return "", fmt.Errorf("repo: unsafe path traversal %q", relSlashPath)
		}
	}

	cleaned := path.Clean(relSlashPath)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		return "", fmt.Errorf("repo: unsafe cleaned path %q", relSlashPath)
	}
	return cleaned, nil
}

func safeJoin(destRoot, relSlashPath string) (string, error) {
	cleaned, err := ValidateRelPath(relSlashPath)
	if err != nil {
		return "", err
	}

	target := filepath.Join(destRoot, filepath.FromSlash(cleaned))
	relCheck, err := filepath.Rel(destRoot, target)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("repo: path escapes destination root: %q", relSlashPath)
	}
	return target, nil
}

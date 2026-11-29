package adb

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"droidshadow/server/internal/repo"
)

// RestoreOptions configures selective or full snapshot push-back to an Android device via ADB.
type RestoreOptions struct {
	Serial       string
	SnapshotID   string
	RemoteRoot   string
	Paths        []string
	Conflict     string // "skip" (default) or "overwrite"
	WriteNoMedia bool   // create .nomedia inside sandbox remote_root
	SkipErrors   bool
	Progress     func(repo.RestoreProgress)
}

// RestoreResult summarizes files pushed or skipped during an ADB push restore.
type RestoreResult struct {
	SnapshotID    string   `json:"snapshot_id"`
	Serial        string   `json:"serial"`
	RemoteRoot    string   `json:"remote_root"`
	RestoredFiles int      `json:"restored_files"`
	SkippedFiles  int      `json:"skipped_files"`
	RestoredBytes int64    `json:"restored_bytes"`
	Warnings      []string `json:"warnings,omitempty"`
}

func validateRestoreRemoteRoot(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "/sdcard", nil
	}
	clean, err := validateRemoteAbsPath(trimmed)
	if err != nil {
		return "", err
	}
	if clean != "/sdcard" &&
		!strings.HasPrefix(clean, "/sdcard/") &&
		clean != "/storage/emulated/0" &&
		!strings.HasPrefix(clean, "/storage/emulated/0/") {
		return "", fmt.Errorf("adb restore: remote_root must stay within /sdcard or /storage/emulated/0 (got %q)", clean)
	}
	return clean, nil
}

// RestoreToDevice decrypts snapshot files and pushes them onto an attached Android device via ADB.
func RestoreToDevice(ctx context.Context, client *Client, r *repo.Repo, opts RestoreOptions) (*RestoreResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		return nil, errors.New("adb: nil client")
	}
	if r == nil {
		return nil, errors.New("adb: nil repository")
	}

	conflict := strings.ToLower(strings.TrimSpace(opts.Conflict))
	if conflict == "" {
		conflict = "skip"
	}
	if conflict != "skip" && conflict != "overwrite" {
		return nil, fmt.Errorf("adb restore: invalid conflict policy %q", opts.Conflict)
	}

	cleanRoot, err := validateRestoreRemoteRoot(opts.RemoteRoot)
	if err != nil {
		return nil, err
	}

	dev, err := client.ResolveDevice(ctx, opts.Serial)
	if err != nil {
		return nil, err
	}

	snap, err := r.GetSnapshot(opts.SnapshotID)
	if err != nil {
		return nil, err
	}
	entries, err := repo.SelectSnapshotEntries(snap, opts.Paths)
	if err != nil {
		return nil, err
	}

	res := &RestoreResult{
		SnapshotID: snap.ID,
		Serial:     dev.Serial,
		RemoteRoot: cleanRoot,
	}

	if opts.WriteNoMedia {
		if _, sbErr := ValidateSandboxPath(cleanRoot); sbErr == nil {
			if nmErr := client.WriteEmptyRemoteFile(ctx, dev.Serial, path.Join(cleanRoot, ".nomedia")); nmErr != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("failed to write .nomedia in sandbox: %v", nmErr))
			}
		}
	}

	existing := make(map[string]RemoteFile)
	if remoteFiles, _, scanErr := client.ScanRemoteFiles(ctx, dev.Serial, cleanRoot, nil); scanErr == nil {
		for _, rf := range remoteFiles {
			existing[rf.RelPath] = rf
		}
	}

	createdDirs := make(map[string]bool)
	total := len(entries)

	for i, entry := range entries {
		if err := ctx.Err(); err != nil {
			return res, err
		}

		remotePath := path.Join(cleanRoot, entry.Path)
		remoteDir := path.Dir(remotePath)

		if rf, exists := existing[entry.Path]; exists {
			identical := false
			expectedHash := strings.TrimSpace(entry.ContentHash)
			if rf.Size == entry.Size && expectedHash != "" {
				if remoteHash, hashErr := client.HashRemoteFile(ctx, dev.Serial, remotePath); hashErr == nil {
					identical = strings.EqualFold(remoteHash, expectedHash)
				}
			}
			if identical {
				res.SkippedFiles++
				if opts.Progress != nil {
					opts.Progress(repo.RestoreProgress{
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
				res.Warnings = append(res.Warnings, fmt.Sprintf("skipped modified remote file %s (content differs)", entry.Path))
				if opts.Progress != nil {
					opts.Progress(repo.RestoreProgress{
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

		err := pushSingleEntry(ctx, client, r, dev.Serial, entry, remoteDir, remotePath, createdDirs)
		if err != nil {
			if opts.SkipErrors && ctx.Err() == nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("failed to push %s: %v", entry.Path, err))
				if opts.Progress != nil {
					opts.Progress(repo.RestoreProgress{
						Current: i + 1,
						Total:   total,
						Path:    entry.Path,
						Bytes:   entry.Size,
						Skipped: true,
					})
				}
				continue
			}
			return res, err
		}

		res.RestoredFiles++
		res.RestoredBytes += entry.Size
		if opts.Progress != nil {
			opts.Progress(repo.RestoreProgress{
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

func pushSingleEntry(
	ctx context.Context,
	client *Client,
	r *repo.Repo,
	serial string,
	entry repo.FileEntry,
	remoteDir string,
	remotePath string,
	createdDirs map[string]bool,
) error {
	if !createdDirs[remoteDir] {
		if err := client.EnsureRemoteDir(ctx, serial, remoteDir); err != nil {
			return err
		}
		createdDirs[remoteDir] = true
	}

	tmp, err := os.CreateTemp("", "ds-push-*")
	if err != nil {
		return fmt.Errorf("create temp file for push: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	readErr := r.ReadFileTo(entry, tmp)
	closeErr := tmp.Close()
	if readErr != nil {
		return readErr
	}
	if closeErr != nil {
		return closeErr
	}

	if entry.MtimeNs > 0 {
		mtime := time.Unix(0, entry.MtimeNs)
		_ = os.Chtimes(tmpPath, mtime, mtime)
	}
	if err := client.PushFile(ctx, serial, tmpPath, remotePath); err != nil {
		return err
	}
	if entry.MtimeNs > 0 {
		// Best-effort mtime sync; some Android FUSE/ROM setups disallow shell touch on /sdcard.
		_ = client.SetRemoteMtime(ctx, serial, remotePath, time.Unix(0, entry.MtimeNs))
	}
	return nil
}

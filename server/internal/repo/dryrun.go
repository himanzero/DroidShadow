package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxSampleConflicts = 50

// TargetDiffResult summarizes a read-only restore impact comparison without modifying any files.
type TargetDiffResult struct {
	Target              string   `json:"target"` // "local" | "adb"
	Destination         string   `json:"destination"`
	Conflict            string   `json:"conflict"`
	TotalFiles          int      `json:"total_files"`
	ToCreateFiles       int      `json:"to_create_files"`
	ToCreateBytes       int64    `json:"to_create_bytes"`
	IdenticalFiles      int      `json:"identical_files"`
	ConflictFiles       int      `json:"conflict_files"`
	ConflictBytes       int64    `json:"conflict_bytes"`
	WillSkipFiles       int      `json:"will_skip_files"`
	WillOverwriteFiles  int      `json:"will_overwrite_files"`
	EstimatedWriteBytes int64    `json:"estimated_write_bytes"`
	AvailableBytes      int64    `json:"available_bytes"` // -1 if unavailable
	SpaceSufficient     *bool    `json:"space_sufficient,omitempty"`
	SampleConflicts     []string `json:"sample_conflicts,omitempty"`
	Warnings            []string `json:"warnings,omitempty"`
}

// DryRunLocalRestore simulates restoring opts.SnapshotID into opts.DestDir without creating directories or files.
func DryRunLocalRestore(ctx context.Context, r *Repo, opts RestoreOptions) (*TargetDiffResult, error) {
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
	res := &TargetDiffResult{
		Target:         "local",
		Destination:    destRoot,
		Conflict:       conflict,
		TotalFiles:     len(entries),
		AvailableBytes: -1,
	}

	destExists := false
	if fi, statErr := os.Stat(destRoot); statErr == nil {
		if !fi.IsDir() {
			return nil, fmt.Errorf("repo: restore destination %s exists and is not a directory", destRoot)
		}
		destExists = true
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

		skipped := false
		if destExists {
			if fi, statErr := os.Stat(target); statErr == nil && !fi.IsDir() {
				if fileMatchesContentHash(target, entry.Size, entry.ContentHash) {
					res.IdenticalFiles++
					skipped = true
				} else {
					res.ConflictFiles++
					res.ConflictBytes += entry.Size
					if len(res.SampleConflicts) < maxSampleConflicts {
						res.SampleConflicts = append(res.SampleConflicts, entry.Path)
					}
					if conflict == "skip" {
						res.WillSkipFiles++
						skipped = true
					} else {
						res.WillOverwriteFiles++
						res.EstimatedWriteBytes += entry.Size
					}
				}
			} else {
				res.ToCreateFiles++
				res.ToCreateBytes += entry.Size
				res.EstimatedWriteBytes += entry.Size
			}
		} else {
			res.ToCreateFiles++
			res.ToCreateBytes += entry.Size
			res.EstimatedWriteBytes += entry.Size
		}

		if opts.Progress != nil {
			opts.Progress(RestoreProgress{
				Current: i + 1,
				Total:   total,
				Path:    entry.Path,
				Bytes:   entry.Size,
				Skipped: skipped,
			})
		}
	}

	if avail, ok := availableBytesAtPath(destRoot); ok {
		res.AvailableBytes = avail
		sufficient := avail >= res.EstimatedWriteBytes
		res.SpaceSufficient = &sufficient
		if !sufficient {
			res.Warnings = append(res.Warnings, fmt.Sprintf("insufficient disk space: need %d bytes, available %d bytes", res.EstimatedWriteBytes, avail))
		}
	}

	return res, nil
}

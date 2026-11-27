package repo

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// GCOptions configures snapshot pruning and pack compaction.
type GCOptions struct {
	KeepLast int  `json:"keep_last"`
	DryRun   bool `json:"dry_run"`
}

// GCReport summarizes the results of a garbage collection and pack compaction run.
type GCReport struct {
	PrunedSnapshots []string `json:"pruned_snapshots,omitempty"`
	TotalSnapshots  int      `json:"total_snapshots"`
	LiveChunks      int      `json:"live_chunks"`
	RemovedChunks   int      `json:"removed_chunks"`
	RemovedPacks    int      `json:"removed_packs"`
	CompactedPacks  int      `json:"compacted_packs"`
	ReclaimedBytes  int64    `json:"reclaimed_bytes"`
	DryRun          bool     `json:"dry_run"`
}

// DeleteSnapshot removes a single snapshot manifest by ID.
func (r *Repo) DeleteSnapshot(id string) error {
	if !isSafeID(id) {
		return fmt.Errorf("repo: invalid snapshot id %q", id)
	}
	target := filepath.Join(r.root, "snapshots", id+".snap")
	if _, err := os.Stat(target); err != nil {
		if os.IsNotExist(err) {
			return ErrSnapshotNotFound
		}
		return fmt.Errorf("repo: stat snapshot %s: %w", id, err)
	}
	if err := os.Remove(target); err != nil {
		return fmt.Errorf("repo: delete snapshot %s: %w", id, err)
	}
	return nil
}

// PruneSnapshots deletes snapshots beyond the newest keepLast entries and returns their IDs.
func (r *Repo) PruneSnapshots(keepLast int) ([]string, error) {
	if keepLast <= 0 {
		return nil, nil
	}
	snaps, err := r.ListSnapshots()
	if err != nil {
		return nil, err
	}
	if len(snaps) <= keepLast {
		return nil, nil
	}
	pruned := make([]string, 0, len(snaps)-keepLast)
	for _, s := range snaps[keepLast:] {
		if err := r.DeleteSnapshot(s.ID); err != nil {
			return pruned, err
		}
		pruned = append(pruned, s.ID)
	}
	return pruned, nil
}

// GC prunes optional older snapshots, marks all chunks referenced by remaining snapshots,
// deletes unreferenced packs, and compacts partially-dead pack files.
func (r *Repo) GC(opts GCOptions) (*GCReport, error) {
	report := &GCReport{
		DryRun: opts.DryRun,
	}

	snaps, err := r.ListSnapshots()
	if err != nil {
		return nil, err
	}

	if opts.KeepLast > 0 && len(snaps) > opts.KeepLast {
		for _, s := range snaps[opts.KeepLast:] {
			report.PrunedSnapshots = append(report.PrunedSnapshots, s.ID)
			if !opts.DryRun {
				if err := r.DeleteSnapshot(s.ID); err != nil {
					return nil, err
				}
			}
		}
		snaps = snaps[:opts.KeepLast]
	}
	report.TotalSnapshots = len(snaps)

	referenced := make(map[string]struct{})
	for _, s := range snaps {
		for _, f := range s.Files {
			for _, cid := range f.Chunks {
				referenced[cid] = struct{}{}
			}
		}
		for _, ref := range s.Structured {
			for _, cid := range ref.Chunks {
				referenced[cid] = struct{}{}
			}
		}
		for _, page := range s.HomescreenPages {
			for _, cid := range page.Chunks {
				referenced[cid] = struct{}{}
			}
		}
	}

	r.packMu.Lock()
	defer r.packMu.Unlock()

	if !opts.DryRun && r.activePack != nil {
		if err := r.activePack.Close(); err != nil {
			return nil, fmt.Errorf("repo: close active pack before gc: %w", err)
		}
		r.activePack = nil
		r.activePackID = ""
		r.activePackSize = 0
	}

	allLocs := r.index.All()
	liveByPack := make(map[string][]ChunkLoc)
	deadByPack := make(map[string]int)
	deadBytesByPack := make(map[string]int64)
	untouchedLocs := make([]ChunkLoc, 0, len(allLocs))

	for _, loc := range allLocs {
		if _, ok := referenced[loc.ID]; ok {
			liveByPack[loc.PackID] = append(liveByPack[loc.PackID], loc)
			report.LiveChunks++
		} else {
			deadByPack[loc.PackID]++
			deadBytesByPack[loc.PackID] += int64(packHeaderSize) + int64(loc.SealedLen)
			report.RemovedChunks++
		}
	}

	dataDir := filepath.Join(r.root, "data")
	dirEntries, err := os.ReadDir(dataDir)
	if err != nil {
		return nil, fmt.Errorf("repo: read data dir: %w", err)
	}

	var packNames []string
	for _, e := range dirEntries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "pack-") && strings.HasSuffix(name, ".pack") {
			packNames = append(packNames, name)
		}
	}
	sort.Strings(packNames)

	maxPack := r.cfg.MaxPackSize
	if maxPack <= 0 {
		maxPack = DefaultMaxPackSize
	}

	var newPack *os.File
	var newPackID string
	var newPackSize int64
	defer func() {
		if newPack != nil {
			_ = newPack.Close()
		}
	}()

	openFreshPack := func() error {
		if newPack != nil {
			if err := newPack.Close(); err != nil {
				return err
			}
			newPack = nil
		}
		newPackID = fmt.Sprintf("pack-%08d.pack", r.nextPackSeq)
		r.nextPackSeq++
		f, err := os.OpenFile(filepath.Join(dataDir, newPackID), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return fmt.Errorf("repo: create compacted pack %s: %w", newPackID, err)
		}
		newPack = f
		newPackSize = 0
		return nil
	}

	for _, packName := range packNames {
		packPath := filepath.Join(dataDir, packName)
		liveLocs := liveByPack[packName]
		deadCount := deadByPack[packName]

		if len(liveLocs) == 0 {
			info, statErr := os.Stat(packPath)
			if statErr == nil {
				report.ReclaimedBytes += info.Size()
			}
			report.RemovedPacks++
			if !opts.DryRun {
				if err := os.Remove(packPath); err != nil && !os.IsNotExist(err) {
					return nil, fmt.Errorf("repo: remove empty pack %s: %w", packName, err)
				}
			}
			continue
		}

		if deadCount == 0 {
			// Pack is 100% live; keep as-is without copying.
			untouchedLocs = append(untouchedLocs, liveLocs...)
			continue
		}

		// Pack has both live and dead chunks -> compact live chunks into fresh pack(s).
		report.CompactedPacks++
		report.ReclaimedBytes += deadBytesByPack[packName]

		if opts.DryRun {
			continue
		}

		sort.Slice(liveLocs, func(i, j int) bool {
			return liveLocs[i].Offset < liveLocs[j].Offset
		})

		srcFile, err := os.Open(packPath)
		if err != nil {
			return nil, fmt.Errorf("repo: open pack %s for compaction: %w", packName, err)
		}

		for _, loc := range liveLocs {
			recordLen := int64(packHeaderSize) + int64(loc.SealedLen)
			if newPack == nil || (newPackSize > 0 && newPackSize+recordLen > maxPack) {
				if err := openFreshPack(); err != nil {
					_ = srcFile.Close()
					return nil, err
				}
			}

			frame := make([]byte, recordLen)
			if _, err := srcFile.ReadAt(frame, loc.Offset); err != nil && err != io.EOF {
				_ = srcFile.Close()
				return nil, fmt.Errorf("repo: read chunk %s from %s: %w", loc.ID, packName, err)
			}
			n, err := newPack.Write(frame)
			if err != nil {
				_ = srcFile.Close()
				return nil, fmt.Errorf("repo: write compacted chunk %s: %w", loc.ID, err)
			}
			updated := loc
			updated.PackID = newPackID
			updated.Offset = newPackSize
			newPackSize += int64(n)
			untouchedLocs = append(untouchedLocs, updated)
		}
		_ = srcFile.Close()

		if err := os.Remove(packPath); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("repo: remove compacted pack %s: %w", packName, err)
		}
	}

	if opts.DryRun {
		return report, nil
	}

	if newPack != nil {
		if err := newPack.Close(); err != nil {
			return nil, fmt.Errorf("repo: close compacted pack %s: %w", newPackID, err)
		}
		newPack = nil
	}

	sort.Slice(untouchedLocs, func(i, j int) bool {
		if untouchedLocs[i].PackID == untouchedLocs[j].PackID {
			return untouchedLocs[i].Offset < untouchedLocs[j].Offset
		}
		return untouchedLocs[i].PackID < untouchedLocs[j].PackID
	})

	if err := r.index.ReplaceAll(untouchedLocs); err != nil {
		return nil, err
	}

	return report, nil
}

package repo

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"lukechampine.com/blake3"
)

const maxVerifyIssues = 200

// VerifyProgress reports live progress while verifying encrypted pack chunks and snapshots.
type VerifyProgress struct {
	Phase         string `json:"phase"`
	Current       int    `json:"current"`
	Total         int    `json:"total"`
	Path          string `json:"path,omitempty"`
	VerifiedBytes int64  `json:"verified_bytes"`
	ErrorCount    int    `json:"error_count"`
}

// VerifyIssue describes a single integrity error or warning found during verification.
type VerifyIssue struct {
	Severity   string `json:"severity"` // "error" | "warning"
	Scope      string `json:"scope"`    // "snapshot" | "chunk" | "file" | "structured" | "homescreen"
	SnapshotID string `json:"snapshot_id,omitempty"`
	Path       string `json:"path,omitempty"`
	ChunkID    string `json:"chunk_id,omitempty"`
	Message    string `json:"message"`
}

// VerifyOptions configures single-snapshot or vault-wide integrity verification.
type VerifyOptions struct {
	SnapshotID      string
	Paths           []string
	CheckFiles      bool
	CheckStructured bool
	Progress        func(VerifyProgress)
}

// VerifyReport summarizes the outcome of a zero-disk integrity check.
type VerifyReport struct {
	Scope               string        `json:"scope"` // "vault" | "snapshot"
	SnapshotID          string        `json:"snapshot_id,omitempty"`
	SnapshotsChecked    int           `json:"snapshots_checked"`
	SnapshotsFailed     int           `json:"snapshots_failed"`
	UniqueChunksChecked int           `json:"unique_chunks_checked"`
	UniqueChunksFailed  int           `json:"unique_chunks_failed"`
	FilesChecked        int           `json:"files_checked"`
	FilesFailed         int           `json:"files_failed"`
	VerifiedBytes       int64         `json:"verified_bytes"`
	StructuredChecked   int           `json:"structured_checked"`
	StructuredFailed    int           `json:"structured_failed"`
	DurationMs          int64         `json:"duration_ms"`
	Status              string        `json:"status"` // "passed" | "failed"
	Issues              []VerifyIssue `json:"issues,omitempty"`
	TruncatedIssues     int           `json:"truncated_issues,omitempty"`
}

// Verify decrypts and verifies referenced pack chunks, file hashes, and optional structured blobs in memory.
// It never writes plaintext to disk.
func Verify(ctx context.Context, r *Repo, opts VerifyOptions) (*VerifyReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return nil, fmt.Errorf("repo: nil repository")
	}
	if !opts.CheckFiles && !opts.CheckStructured {
		opts.CheckFiles = true
	}

	start := time.Now()
	if strings.TrimSpace(opts.SnapshotID) != "" {
		rep, err := verifySingleSnapshot(ctx, r, opts)
		if rep != nil {
			rep.DurationMs = time.Since(start).Milliseconds()
		}
		return rep, err
	}

	rep, err := verifyEntireVault(ctx, r, opts)
	if rep != nil {
		rep.DurationMs = time.Since(start).Milliseconds()
	}
	return rep, err
}

func appendVerifyIssue(rep *VerifyReport, issue VerifyIssue) {
	if len(rep.Issues) < maxVerifyIssues {
		rep.Issues = append(rep.Issues, issue)
		return
	}
	rep.TruncatedIssues++
}

func finalizeVerifyStatus(rep *VerifyReport) {
	if rep.SnapshotsFailed == 0 &&
		rep.UniqueChunksFailed == 0 &&
		rep.FilesFailed == 0 &&
		rep.StructuredFailed == 0 {
		rep.Status = "passed"
	} else {
		rep.Status = "failed"
	}
}

func verifySingleSnapshot(ctx context.Context, r *Repo, opts VerifyOptions) (*VerifyReport, error) {
	snap, err := r.GetSnapshot(opts.SnapshotID)
	if err != nil {
		return nil, err
	}
	entries, err := SelectSnapshotEntries(snap, opts.Paths)
	if err != nil {
		return nil, err
	}

	rep := &VerifyReport{
		Scope:            "snapshot",
		SnapshotID:       snap.ID,
		SnapshotsChecked: 1,
	}

	chunkSeen := make(map[string]bool)
	chunkErrs := make(map[string]error)

	checkChunk := func(chunkID, snapID, itemPath string) ([]byte, error) {
		norm := strings.ToLower(strings.TrimSpace(chunkID))
		data, getErr := r.GetChunk(norm)
		if !chunkSeen[norm] {
			chunkSeen[norm] = true
			rep.UniqueChunksChecked++
			if getErr != nil {
				rep.UniqueChunksFailed++
				chunkErrs[norm] = getErr
				appendVerifyIssue(rep, VerifyIssue{
					Severity:   "error",
					Scope:      "chunk",
					SnapshotID: snapID,
					Path:       itemPath,
					ChunkID:    norm,
					Message:    getErr.Error(),
				})
			} else {
				rep.VerifiedBytes += int64(len(data))
			}
		}
		return data, getErr
	}

	if opts.CheckFiles {
		total := len(entries)
		for i, entry := range entries {
			if err := ctx.Err(); err != nil {
				return rep, err
			}
			rep.FilesChecked++
			fileFailed := false
			var decodedSize int64
			var fileHasher *blake3.Hasher
			if strings.TrimSpace(entry.ContentHash) != "" {
				fileHasher = blake3.New(32, nil)
			}

			for _, cid := range entry.Chunks {
				if err := ctx.Err(); err != nil {
					return rep, err
				}
				data, chunkErr := checkChunk(cid, snap.ID, entry.Path)
				if chunkErr != nil {
					fileFailed = true
					break
				}
				decodedSize += int64(len(data))
				if fileHasher != nil {
					_, _ = fileHasher.Write(data)
				}
			}

			if !fileFailed && decodedSize != entry.Size {
				fileFailed = true
				appendVerifyIssue(rep, VerifyIssue{
					Severity:   "error",
					Scope:      "file",
					SnapshotID: snap.ID,
					Path:       entry.Path,
					Message:    fmt.Sprintf("decoded size mismatch: expected %d bytes, got %d", entry.Size, decodedSize),
				})
			}
			if !fileFailed && fileHasher != nil {
				actual := hex.EncodeToString(fileHasher.Sum(nil))
				if !strings.EqualFold(actual, strings.TrimSpace(entry.ContentHash)) {
					fileFailed = true
					appendVerifyIssue(rep, VerifyIssue{
						Severity:   "error",
						Scope:      "file",
						SnapshotID: snap.ID,
						Path:       entry.Path,
						Message:    fmt.Sprintf("content hash mismatch: expected %s, got %s", entry.ContentHash, actual),
					})
				}
			}
			if fileFailed {
				rep.FilesFailed++
			}

			if opts.Progress != nil {
				opts.Progress(VerifyProgress{
					Phase:         "verifying_chunks",
					Current:       i + 1,
					Total:         total,
					Path:          entry.Path,
					VerifiedBytes: rep.VerifiedBytes,
					ErrorCount:    rep.UniqueChunksFailed + rep.FilesFailed,
				})
			}
		}

		if len(opts.Paths) == 0 {
			for _, page := range snap.HomescreenPages {
				if err := ctx.Err(); err != nil {
					return rep, err
				}
				pageHasher := blake3.New(32, nil)
				pageFailed := false
				for _, cid := range page.Chunks {
					data, chunkErr := checkChunk(cid, snap.ID, fmt.Sprintf("homescreen[%d]", page.Index))
					if chunkErr != nil {
						pageFailed = true
						break
					}
					_, _ = pageHasher.Write(data)
				}
				if !pageFailed && strings.TrimSpace(page.ContentHash) != "" {
					actual := hex.EncodeToString(pageHasher.Sum(nil))
					if !strings.EqualFold(actual, strings.TrimSpace(page.ContentHash)) {
						appendVerifyIssue(rep, VerifyIssue{
							Severity:   "error",
							Scope:      "homescreen",
							SnapshotID: snap.ID,
							Path:       fmt.Sprintf("homescreen[%d]", page.Index),
							Message:    fmt.Sprintf("homescreen page hash mismatch: expected %s, got %s", page.ContentHash, actual),
						})
					}
				}
			}
		}
	}

	if opts.CheckStructured && len(snap.Structured) > 0 {
		kinds := make([]string, 0, len(snap.Structured))
		for k := range snap.Structured {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)

		for idx, kind := range kinds {
			if err := ctx.Err(); err != nil {
				return rep, err
			}
			ref := snap.Structured[kind]
			rep.StructuredChecked++
			blobHasher := blake3.New(32, nil)
			blobFailed := false
			for _, cid := range ref.Chunks {
				data, chunkErr := checkChunk(cid, snap.ID, "structured/"+kind)
				if chunkErr != nil {
					blobFailed = true
					break
				}
				_, _ = blobHasher.Write(data)
			}
			if !blobFailed && strings.TrimSpace(ref.ContentHash) != "" {
				actual := hex.EncodeToString(blobHasher.Sum(nil))
				if !strings.EqualFold(actual, strings.TrimSpace(ref.ContentHash)) {
					blobFailed = true
					appendVerifyIssue(rep, VerifyIssue{
						Severity:   "error",
						Scope:      "structured",
						SnapshotID: snap.ID,
						Path:       kind,
						Message:    fmt.Sprintf("structured content hash mismatch: expected %s, got %s", ref.ContentHash, actual),
					})
				}
			}
			if blobFailed {
				rep.StructuredFailed++
			}
			if opts.Progress != nil {
				opts.Progress(VerifyProgress{
					Phase:         "verifying_structured",
					Current:       idx + 1,
					Total:         len(kinds),
					Path:          kind,
					VerifiedBytes: rep.VerifiedBytes,
					ErrorCount:    rep.UniqueChunksFailed + rep.FilesFailed + rep.StructuredFailed,
				})
			}
		}
	}

	finalizeVerifyStatus(rep)
	return rep, nil
}

func verifyEntireVault(ctx context.Context, r *Repo, opts VerifyOptions) (*VerifyReport, error) {
	rep := &VerifyReport{
		Scope: "vault",
	}

	snapDir := filepath.Join(r.root, "snapshots")
	dirEntries, err := os.ReadDir(snapDir)
	if err != nil {
		return nil, fmt.Errorf("repo: list snapshots for verify: %w", err)
	}

	var snapIDs []string
	for _, de := range dirEntries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".snap") {
			continue
		}
		snapIDs = append(snapIDs, strings.TrimSuffix(de.Name(), ".snap"))
	}
	sort.Strings(snapIDs)

	snaps := make([]*Snapshot, 0, len(snapIDs))
	uniqueChunks := make(map[string]struct{})
	chunkSampleRef := make(map[string][2]string) // chunkID -> [snapshotID, path]

	recordChunkRef := func(cid, snapID, itemPath string) {
		norm := strings.ToLower(strings.TrimSpace(cid))
		if norm == "" {
			return
		}
		uniqueChunks[norm] = struct{}{}
		if _, exists := chunkSampleRef[norm]; !exists {
			chunkSampleRef[norm] = [2]string{snapID, itemPath}
		}
	}

	for _, id := range snapIDs {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		rep.SnapshotsChecked++
		snap, getErr := r.GetSnapshot(id)
		if getErr != nil {
			rep.SnapshotsFailed++
			appendVerifyIssue(rep, VerifyIssue{
				Severity:   "error",
				Scope:      "snapshot",
				SnapshotID: id,
				Message:    getErr.Error(),
			})
			continue
		}
		snaps = append(snaps, snap)

		for _, f := range snap.Files {
			for _, cid := range f.Chunks {
				recordChunkRef(cid, snap.ID, f.Path)
			}
		}
		for _, page := range snap.HomescreenPages {
			for _, cid := range page.Chunks {
				recordChunkRef(cid, snap.ID, fmt.Sprintf("homescreen[%d]", page.Index))
			}
		}
		for kind, ref := range snap.Structured {
			for _, cid := range ref.Chunks {
				recordChunkRef(cid, snap.ID, "structured/"+kind)
			}
		}
	}

	chunkList := make([]string, 0, len(uniqueChunks))
	for cid := range uniqueChunks {
		chunkList = append(chunkList, cid)
	}
	sort.Strings(chunkList)

	failedChunks := make(map[string]error)
	totalChunks := len(chunkList)
	for i, cid := range chunkList {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		rep.UniqueChunksChecked++
		data, getErr := r.GetChunk(cid)
		if getErr != nil {
			failedChunks[cid] = getErr
			rep.UniqueChunksFailed++
			ref := chunkSampleRef[cid]
			appendVerifyIssue(rep, VerifyIssue{
				Severity:   "error",
				Scope:      "chunk",
				SnapshotID: ref[0],
				Path:       ref[1],
				ChunkID:    cid,
				Message:    getErr.Error(),
			})
		} else {
			rep.VerifiedBytes += int64(len(data))
		}
		if opts.Progress != nil {
			opts.Progress(VerifyProgress{
				Phase:         "verifying_chunks",
				Current:       i + 1,
				Total:         totalChunks,
				Path:          cid,
				VerifiedBytes: rep.VerifiedBytes,
				ErrorCount:    rep.SnapshotsFailed + rep.UniqueChunksFailed,
			})
		}
	}

	for _, snap := range snaps {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		for _, f := range snap.Files {
			rep.FilesChecked++
			for _, cid := range f.Chunks {
				norm := strings.ToLower(strings.TrimSpace(cid))
				if cerr, bad := failedChunks[norm]; bad {
					rep.FilesFailed++
					appendVerifyIssue(rep, VerifyIssue{
						Severity:   "error",
						Scope:      "file",
						SnapshotID: snap.ID,
						Path:       f.Path,
						ChunkID:    norm,
						Message:    fmt.Sprintf("referenced chunk failed verification: %v", cerr),
					})
					break
				}
			}
		}

		if opts.CheckStructured && len(snap.Structured) > 0 {
			kinds := make([]string, 0, len(snap.Structured))
			for k := range snap.Structured {
				kinds = append(kinds, k)
			}
			sort.Strings(kinds)
			for _, kind := range kinds {
				if err := ctx.Err(); err != nil {
					return rep, err
				}
				ref := snap.Structured[kind]
				rep.StructuredChecked++
				var chunkBad error
				for _, cid := range ref.Chunks {
					if cerr, bad := failedChunks[strings.ToLower(strings.TrimSpace(cid))]; bad {
						chunkBad = cerr
						break
					}
				}
				if chunkBad != nil {
					rep.StructuredFailed++
					appendVerifyIssue(rep, VerifyIssue{
						Severity:   "error",
						Scope:      "structured",
						SnapshotID: snap.ID,
						Path:       kind,
						Message:    fmt.Sprintf("referenced chunk failed verification: %v", chunkBad),
					})
					continue
				}
				if err := r.ReadChunksTo(ref.Chunks, ref.ContentHash, io.Discard); err != nil {
					rep.StructuredFailed++
					appendVerifyIssue(rep, VerifyIssue{
						Severity:   "error",
						Scope:      "structured",
						SnapshotID: snap.ID,
						Path:       kind,
						Message:    err.Error(),
					})
				}
			}
		}
	}

	finalizeVerifyStatus(rep)
	return rep, nil
}

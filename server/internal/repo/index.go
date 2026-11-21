package repo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// ChunkIndex maintains an in-memory map backed by an append-only NDJSON index file.
type ChunkIndex struct {
	mu      sync.RWMutex
	path    string
	file    *os.File
	entries map[string]ChunkLoc
	seqByID map[string]uint64
	seq     uint64
}

// LoadIndex reads existing index entries from path and opens it for appending.
// An incomplete trailing line (e.g. from an abrupt crash) is ignored and truncated cleanly.
func LoadIndex(path string) (*ChunkIndex, error) {
	entries := make(map[string]ChunkLoc)
	seqByID := make(map[string]uint64)
	var seq uint64

	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("repo: read index %s: %w", path, err)
	}

	var validEnd int64
	if len(raw) > 0 {
		offset := 0
		for offset < len(raw) {
			nl := bytes.IndexByte(raw[offset:], '\n')
			if nl < 0 {
				// Incomplete trailing line without newline; discard on truncate below.
				break
			}
			lineEnd := offset + nl
			line := bytes.TrimSpace(raw[offset:lineEnd])
			offset = lineEnd + 1

			if len(line) == 0 {
				validEnd = int64(offset)
				continue
			}

			var loc ChunkLoc
			if err := json.Unmarshal(line, &loc); err != nil {
				// Treat corrupt trailing line at EOF gracefully; fail on mid-file corruption.
				if offset >= len(raw) {
					break
				}
				return nil, fmt.Errorf("repo: corrupt index line at offset %d: %w", offset, err)
			}
			if _, exists := entries[loc.ID]; !exists {
				seq++
				seqByID[loc.ID] = seq
			}
			entries[loc.ID] = loc
			validEnd = int64(offset)
		}

		if validEnd < int64(len(raw)) {
			if err := os.Truncate(path, validEnd); err != nil {
				return nil, fmt.Errorf("repo: truncate incomplete index tail: %w", err)
			}
		}
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("repo: open index for append: %w", err)
	}

	return &ChunkIndex{
		path:    path,
		file:    f,
		entries: entries,
		seqByID: seqByID,
		seq:     seq,
	}, nil
}

// Has reports whether chunk id exists in the index.
func (idx *ChunkIndex) Has(id string) bool {
	idx.mu.RLock()
	_, ok := idx.entries[id]
	idx.mu.RUnlock()
	return ok
}

// Get retrieves chunk location metadata by chunk id.
func (idx *ChunkIndex) Get(id string) (ChunkLoc, bool) {
	idx.mu.RLock()
	loc, ok := idx.entries[id]
	idx.mu.RUnlock()
	return loc, ok
}

// HasBatch returns the subset of ids that are NOT present in the index, preserving order.
func (idx *ChunkIndex) HasBatch(ids []string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	missing := make([]string, 0)
	for _, id := range ids {
		if _, ok := idx.entries[id]; !ok {
			missing = append(missing, id)
		}
	}
	return missing
}

// Put records a new ChunkLoc in memory and appends it to the backing file.
func (idx *ChunkIndex) Put(loc ChunkLoc) error {
	line, err := json.Marshal(loc)
	if err != nil {
		return fmt.Errorf("repo: marshal chunk loc: %w", err)
	}
	line = append(line, '\n')

	idx.mu.Lock()
	defer idx.mu.Unlock()

	if _, exists := idx.entries[loc.ID]; exists {
		return nil
	}
	if idx.file == nil {
		return io.ErrClosedPipe
	}
	if _, err := idx.file.Write(line); err != nil {
		return fmt.Errorf("repo: append index entry: %w", err)
	}
	idx.seq++
	idx.entries[loc.ID] = loc
	idx.seqByID[loc.ID] = idx.seq
	return nil
}

// CurrentSeq returns the latest monotonic insertion sequence number.
func (idx *ChunkIndex) CurrentSeq() uint64 {
	idx.mu.RLock()
	s := idx.seq
	idx.mu.RUnlock()
	return s
}

// GetWithSeq retrieves chunk location metadata and its insertion sequence number.
func (idx *ChunkIndex) GetWithSeq(id string) (ChunkLoc, uint64, bool) {
	idx.mu.RLock()
	loc, ok := idx.entries[id]
	seq := idx.seqByID[id]
	idx.mu.RUnlock()
	return loc, seq, ok
}

// Count returns the number of indexed unique chunks.
func (idx *ChunkIndex) Count() int {
	idx.mu.RLock()
	n := len(idx.entries)
	idx.mu.RUnlock()
	return n
}

// All returns a snapshot slice of all indexed chunk locations.
func (idx *ChunkIndex) All() []ChunkLoc {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	out := make([]ChunkLoc, 0, len(idx.entries))
	for _, loc := range idx.entries {
		out = append(out, loc)
	}
	return out
}

// ReplaceAll atomically replaces the NDJSON index file with locs and refreshes in-memory maps.
func (idx *ChunkIndex) ReplaceAll(locs []ChunkLoc) error {
	var buf bytes.Buffer
	entries := make(map[string]ChunkLoc, len(locs))
	seqByID := make(map[string]uint64, len(locs))
	var seq uint64

	for _, loc := range locs {
		line, err := json.Marshal(loc)
		if err != nil {
			return fmt.Errorf("repo: marshal chunk loc: %w", err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
		if _, exists := entries[loc.ID]; !exists {
			seq++
			seqByID[loc.ID] = seq
		}
		entries[loc.ID] = loc
	}

	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.file != nil {
		_ = idx.file.Close()
		idx.file = nil
	}

	dir := filepath.Dir(idx.path)
	tmp, err := os.CreateTemp(dir, ".idx-*")
	if err != nil {
		return fmt.Errorf("repo: create temp index: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(buf.Bytes()); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("repo: write temp index: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, idx.path); err != nil {
		return fmt.Errorf("repo: rename index: %w", err)
	}
	cleanup = false

	f, err := os.OpenFile(idx.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("repo: reopen index: %w", err)
	}
	idx.file = f
	idx.entries = entries
	idx.seqByID = seqByID
	idx.seq = seq
	return nil
}

// Close closes the backing index file.
func (idx *ChunkIndex) Close() error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.file == nil {
		return nil
	}
	err := idx.file.Close()
	idx.file = nil
	return err
}

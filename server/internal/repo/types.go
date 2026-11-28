// Package repo implements DroidShadow's encrypted, deduplicated pack repository,
// incremental snapshot metadata, and directory backup/restore helpers.
package repo

import (
	"time"

	"droidshadow/server/internal/chunker"
)

const (
	// RepoFormatVersion is the current repository format version.
	RepoFormatVersion = 1
	// DefaultMaxPackSize is the target rotation threshold per pack file (64 MiB).
	DefaultMaxPackSize int64 = 64 * 1024 * 1024
)

// RepoConfig stores immutable repository settings in config.json.
type RepoConfig struct {
	Version     int            `json:"version"`
	RepoID      string         `json:"repo_id"`
	CreatedAt   time.Time      `json:"created_at"`
	Chunker     chunker.Config `json:"chunker"`
	MaxPackSize int64          `json:"max_pack_size"`
}

// ChunkLoc maps a chunk BLAKE3 hex ID to its physical location inside a pack file.
type ChunkLoc struct {
	ID         string `json:"id"`
	PackID     string `json:"pack_id"`
	Offset     int64  `json:"offset"`
	SealedLen  uint32 `json:"sealed_len"`
	RawSize    uint32 `json:"raw_size"`
	Compressed bool   `json:"compressed"`
}

// FileEntry describes a single backed-up file within a snapshot.
type FileEntry struct {
	Path        string   `json:"path"`
	Size        int64    `json:"size"`
	MtimeNs     int64    `json:"mtime_ns"`
	Mode        string   `json:"mode"`
	Chunks      []string `json:"chunks"`
	ContentHash string   `json:"content_hash"`
}

// BlobRef describes an exported structured dataset (contacts, SMS, call logs, apps, etc.).
type BlobRef struct {
	Name        string    `json:"name"`
	Size        int64     `json:"size"`
	Chunks      []string  `json:"chunks"`
	ContentHash string    `json:"content_hash"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// HomescreenPage describes a single captured Android homescreen page PNG stored in the pack repo.
type HomescreenPage struct {
	Index       int       `json:"index"`
	Label       string    `json:"label"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Size        int64     `json:"size"`
	Chunks      []string  `json:"chunks"`
	ContentHash string    `json:"content_hash"`
	CapturedAt  time.Time `json:"captured_at"`
}

// SnapshotStats records deduplication and transfer metrics for a snapshot.
type SnapshotStats struct {
	TotalFiles      int   `json:"total_files"`
	UnchangedFiles  int   `json:"unchanged_files"`
	ChangedFiles    int   `json:"changed_files"`
	TotalBytes      int64 `json:"total_bytes"`
	NewChunks       int   `json:"new_chunks"`
	ReusedChunks    int   `json:"reused_chunks"`
	UploadedBytes   int64 `json:"uploaded_bytes"`
	StoredBytes     int64 `json:"stored_bytes"`
	DedupSavedBytes int64 `json:"dedup_saved_bytes"`
	DurationMs      int64 `json:"duration_ms"`
}

// Snapshot represents an immutable point-in-time backup manifest.
type Snapshot struct {
	ID              string             `json:"id"`
	ParentID        string             `json:"parent_id,omitempty"`
	DeviceID        string             `json:"device_id"`
	DeviceModel     string             `json:"device_model,omitempty"`
	Source          string             `json:"source"`
	CreatedAt       time.Time          `json:"created_at"`
	Files           []FileEntry        `json:"files"`
	Structured      map[string]BlobRef `json:"structured,omitempty"`
	HomescreenPages []HomescreenPage   `json:"homescreen_pages,omitempty"`
	Stats           SnapshotStats      `json:"stats"`
	Tags            []string           `json:"tags,omitempty"`
	Incomplete      bool               `json:"incomplete,omitempty"`
	SkippedFiles    int                `json:"skipped_files,omitempty"`
	InterruptReason string             `json:"interrupt_reason,omitempty"`
}

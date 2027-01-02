package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"droidshadow/server/internal/repo"
)

var (
	// ErrSessionNotFound is returned when an unknown session ID is referenced.
	ErrSessionNotFound = errors.New("api: session not found")
	// ErrSessionCommitted is returned when mutating an already-committed session.
	ErrSessionCommitted = errors.New("api: session already committed")
)

// Session tracks in-progress backup state between start and commit.
type Session struct {
	mu                      sync.Mutex
	ID                      string
	DeviceID                string
	DeviceModel             string
	AndroidVersion          string
	BaselineID              string
	BaselineFiles           map[string]repo.FileEntry
	BaselineStructured      map[string]repo.BlobRef
	BaselineHomescreenPages []repo.HomescreenPage
	Files                   map[string]repo.FileEntry
	Unchanged               map[string]bool
	Structured              map[string]repo.BlobRef
	StartChunkSeq           uint64
	StartedAt               time.Time
	LastActivity            time.Time
	Committed               bool

	// Managed hybrid wireless sync state (Stage 1.6).
	IsHybrid            bool
	HybridState         string // "pending_ack", "active", "completed", "declined", "canceled", "expired"
	ExpectedDeviceID    string
	PinnedCertFP        string
	Excludes            []string
	HybridDeclineReason string
	HybridWarnings      []string
	HybridSkippedFiles  int
	HybridFilesTotal    int
	HybridLastPath      string
	HybridChunksUp      int
	HybridBytesUp       int64
	hybridNotifyCh      chan struct{}
}

// SessionManager manages active backup sessions in memory.
type SessionManager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}

// NewSessionManager creates an empty thread-safe SessionManager.
func NewSessionManager() *SessionManager {
	return &SessionManager{
		sessions: make(map[string]*Session),
	}
}

// Create initializes and stores a new backup session.
func (m *SessionManager) Create(deviceID, deviceModel, androidVersion, baselineID string, baselineFiles map[string]repo.FileEntry, startChunkSeq uint64) (*Session, error) {
	idBytes := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, idBytes); err != nil {
		return nil, fmt.Errorf("api: generate session id: %w", err)
	}
	if baselineFiles == nil {
		baselineFiles = make(map[string]repo.FileEntry)
	}

	now := time.Now().UTC()
	sess := &Session{
		ID:             hex.EncodeToString(idBytes),
		DeviceID:       deviceID,
		DeviceModel:    deviceModel,
		AndroidVersion: androidVersion,
		BaselineID:     baselineID,
		BaselineFiles:  baselineFiles,
		Files:          make(map[string]repo.FileEntry),
		Unchanged:      make(map[string]bool),
		Structured:     make(map[string]repo.BlobRef),
		StartChunkSeq:  startChunkSeq,
		StartedAt:      now,
		LastActivity:   now,
	}

	m.mu.Lock()
	m.sessions[sess.ID] = sess
	m.mu.Unlock()

	return sess, nil
}

// CreateHybrid initializes and stores a PC-managed hybrid wireless session with a 128-bit ID.
func (m *SessionManager) CreateHybrid(
	deviceID, deviceModel, androidVersion, baselineID string,
	baselineFiles map[string]repo.FileEntry,
	baselineStructured map[string]repo.BlobRef,
	excludes []string,
	startChunkSeq uint64,
) (*Session, error) {
	idBytes := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, idBytes); err != nil {
		return nil, fmt.Errorf("api: generate hybrid session id: %w", err)
	}
	if baselineFiles == nil {
		baselineFiles = make(map[string]repo.FileEntry)
	}
	var baselineStructCopy map[string]repo.BlobRef
	if len(baselineStructured) > 0 {
		baselineStructCopy = make(map[string]repo.BlobRef, len(baselineStructured))
		for k, v := range baselineStructured {
			baselineStructCopy[k] = v
		}
	}

	now := time.Now().UTC()
	sess := &Session{
		ID:                 hex.EncodeToString(idBytes),
		DeviceID:           deviceID,
		DeviceModel:        deviceModel,
		AndroidVersion:     androidVersion,
		BaselineID:         baselineID,
		BaselineFiles:      baselineFiles,
		BaselineStructured: baselineStructCopy,
		Files:              make(map[string]repo.FileEntry),
		Unchanged:          make(map[string]bool),
		Structured:         make(map[string]repo.BlobRef),
		StartChunkSeq:      startChunkSeq,
		StartedAt:          now,
		LastActivity:       now,
		IsHybrid:           true,
		HybridState:        "pending_ack",
		ExpectedDeviceID:   deviceID,
		Excludes:           append([]string(nil), excludes...),
		hybridNotifyCh:     make(chan struct{}, 1),
	}

	m.mu.Lock()
	m.sessions[sess.ID] = sess
	m.mu.Unlock()

	return sess, nil
}

// Delete removes a session from memory (used by hybrid orchestrator cleanup).
func (m *SessionManager) Delete(id string) {
	m.mu.Lock()
	delete(m.sessions, id)
	m.mu.Unlock()
}

// SignalHybrid non-blockingly wakes the PC hybrid orchestrator on state transitions.
func (s *Session) SignalHybrid() {
	if s == nil || s.hybridNotifyCh == nil {
		return
	}
	select {
	case s.hybridNotifyCh <- struct{}{}:
	default:
	}
}

// WaitHybridNotify returns the state-transition notification channel for a hybrid session.
func (s *Session) WaitHybridNotify() <-chan struct{} {
	return s.hybridNotifyCh
}

// MarkHybridCanceled transitions an active/pending hybrid session to canceled and wakes waiters.
func (s *Session) MarkHybridCanceled() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.IsHybrid && (s.HybridState == "pending_ack" || s.HybridState == "active") {
		s.HybridState = "canceled"
	}
	s.mu.Unlock()
	s.SignalHybrid()
}

// HasHybridUploadProgress reports whether Companion has uploaded any new/changed files
// or structured datasets into this hybrid session.
func (s *Session) HasHybridUploadProgress() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.Files) > len(s.Unchanged) || len(s.Structured) > 0
}

// TouchHybridActivity refreshes LastActivity and optional chunk/byte counters during Phase A.
func (s *Session) TouchHybridActivity(chunksDelta int, bytesDelta int64) (filesDone, filesTotal int, lastPath string, active bool) {
	if s == nil {
		return 0, 0, "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.IsHybrid || s.HybridState != "active" {
		return 0, 0, "", false
	}
	s.LastActivity = time.Now().UTC()
	s.HybridChunksUp += chunksDelta
	s.HybridBytesUp += bytesDelta
	done := len(s.Files) - len(s.Unchanged)
	if done < 0 {
		done = 0
	}
	return done, s.HybridFilesTotal, s.HybridLastPath, true
}

// SnapshotPhaseAResult returns a thread-safe copy of non-sandbox Phase A files, unchanged map,
// structured datasets, warnings, and skipped file count for Phase B atomic merge.
func (s *Session) SnapshotPhaseAResult() (
	files []repo.FileEntry,
	unchanged map[string]bool,
	structured map[string]repo.BlobRef,
	warnings []string,
	skipped int,
) {
	s.mu.Lock()
	defer s.mu.Unlock()

	files = make([]repo.FileEntry, 0, len(s.Files))
	unchanged = make(map[string]bool, len(s.Unchanged))
	for p, entry := range s.Files {
		if isAndroidSandboxPath(p) {
			continue
		}
		files = append(files, entry)
		if s.Unchanged[p] {
			unchanged[p] = true
		}
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})

	if len(s.Structured) > 0 {
		structured = make(map[string]repo.BlobRef, len(s.Structured))
		for k, ref := range s.Structured {
			structured[k] = ref
		}
	}
	if len(s.HybridWarnings) > 0 {
		warnings = append([]string(nil), s.HybridWarnings...)
	}
	skipped = s.HybridSkippedFiles
	return files, unchanged, structured, warnings, skipped
}

// CommitHybridIncomplete persists an incomplete ADB-authoritative partial snapshot for a
// managed hybrid session that failed or was canceled after real Phase A upload progress.
func (s *Session) CommitHybridIncomplete(r *repo.Repo, reason string) (*repo.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.Committed || (len(s.Files) <= len(s.Unchanged) && len(s.Structured) == 0) {
		return nil, nil
	}

	paths := make([]string, 0, len(s.Files))
	for p := range s.Files {
		if isAndroidSandboxPath(p) {
			continue
		}
		paths = append(paths, p)
	}
	sort.Strings(paths)

	files := make([]repo.FileEntry, 0, len(paths))
	var stats repo.SnapshotStats
	seenNew := make(map[string]struct{})
	countChunk := func(id string) {
		if _, counted := seenNew[id]; counted {
			stats.ReusedChunks++
			return
		}
		loc, seq, ok := r.ChunkMeta(id)
		if ok && seq > s.StartChunkSeq {
			seenNew[id] = struct{}{}
			stats.NewChunks++
			stats.UploadedBytes += int64(loc.RawSize)
			stats.StoredBytes += int64(loc.SealedLen)
		} else {
			stats.ReusedChunks++
		}
	}

	for _, p := range paths {
		entry := s.Files[p]
		files = append(files, entry)
		stats.TotalFiles++
		stats.TotalBytes += entry.Size
		if s.Unchanged[p] {
			stats.UnchangedFiles++
			stats.ReusedChunks += len(entry.Chunks)
			continue
		}
		stats.ChangedFiles++
		for _, ch := range entry.Chunks {
			countChunk(ch)
		}
	}

	var structuredCopy map[string]repo.BlobRef
	if len(s.Structured) > 0 || len(s.BaselineStructured) > 0 {
		structuredCopy = make(map[string]repo.BlobRef, len(s.Structured)+len(s.BaselineStructured))
		for k, ref := range s.BaselineStructured {
			if k == "device_info" || k == "installed_apps" {
				continue
			}
			structuredCopy[k] = ref
		}
		for k, ref := range s.Structured {
			if k == "device_info" || k == "installed_apps" {
				continue
			}
			structuredCopy[k] = ref
		}
		kinds := make([]string, 0, len(structuredCopy))
		for k := range structuredCopy {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		for _, k := range kinds {
			ref := structuredCopy[k]
			stats.TotalBytes += ref.Size
			for _, ch := range ref.Chunks {
				countChunk(ch)
			}
		}
	}

	if stats.TotalBytes >= stats.UploadedBytes {
		stats.DedupSavedBytes = stats.TotalBytes - stats.UploadedBytes
	}
	stats.DurationMs = time.Since(s.StartedAt).Milliseconds()

	snap := &repo.Snapshot{
		ParentID:        s.BaselineID,
		DeviceID:        s.DeviceID,
		DeviceModel:     s.DeviceModel,
		Source:          "adb",
		CreatedAt:       time.Now().UTC(),
		Files:           files,
		Structured:      structuredCopy,
		Stats:           stats,
		Tags:            []string{"hybrid-wireless", "interrupted"},
		Incomplete:      true,
		SkippedFiles:    s.HybridSkippedFiles,
		InterruptReason: reason,
	}
	if err := r.WriteSnapshot(snap); err != nil {
		return nil, err
	}
	s.Committed = true
	return snap, nil
}

// Get retrieves an active session by ID.
func (m *SessionManager) Get(id string) (*Session, error) {
	m.mu.RLock()
	sess, ok := m.sessions[id]
	m.mu.RUnlock()
	if !ok {
		return nil, ErrSessionNotFound
	}
	return sess, nil
}

// Touch updates the session's last-activity timestamp.
func (s *Session) Touch() {
	s.mu.Lock()
	s.LastActivity = time.Now().UTC()
	s.mu.Unlock()
}

// CleanupExpired evicts stale sessions from memory based on whether they have committed.
func (m *SessionManager) CleanupExpired(now time.Time, uncommittedTTL, committedTTL time.Duration) int {
	m.mu.RLock()
	candidates := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		candidates = append(candidates, s)
	}
	m.mu.RUnlock()

	var expiredIDs []string
	for _, s := range candidates {
		s.mu.Lock()
		if s.IsHybrid && (s.HybridState == "pending_ack" || s.HybridState == "active") {
			s.mu.Unlock()
			continue
		}
		last := s.LastActivity
		if last.IsZero() {
			last = s.StartedAt
		}
		committed := s.Committed
		s.mu.Unlock()

		ttl := uncommittedTTL
		if committed {
			ttl = committedTTL
		}
		if ttl > 0 && now.Sub(last) >= ttl {
			expiredIDs = append(expiredIDs, s.ID)
		}
	}

	if len(expiredIDs) == 0 {
		return 0
	}

	m.mu.Lock()
	removed := 0
	for _, id := range expiredIDs {
		if _, ok := m.sessions[id]; ok {
			delete(m.sessions, id)
			removed++
		}
	}
	m.mu.Unlock()
	return removed
}

// Commit finalizes the session, builds a Snapshot with deduplication stats, and persists it to r.
func (s *Session) Commit(r *repo.Repo, tags []string) (*repo.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.Committed {
		return nil, ErrSessionCommitted
	}

	// If this session only uploaded structured personal datasets (e.g. Android Companion
	// Contacts/SMS/Call Logs/Calendar) without file entries, attach them to the latest
	// existing snapshot instead of creating a separate 0-file snapshot in the timeline.
	if len(s.Files) == 0 && len(s.Structured) > 0 {
		if ids, listErr := r.ListSnapshotIDs(); listErr == nil && len(ids) > 0 {
			var (
				target *repo.Snapshot
				newest *repo.Snapshot
			)
			for _, id := range ids {
				candidate, getErr := r.GetSnapshot(id)
				if getErr != nil {
					continue
				}
				if newest == nil {
					newest = candidate
				}
				if candidate.Source == "adb" {
					target = candidate
					break
				}
			}
			if target == nil {
				target = newest
			}
			if target != nil {
				if target.Structured == nil {
					target.Structured = make(map[string]repo.BlobRef, len(s.Structured))
				}
				for k, ref := range s.Structured {
					if k == "device_info" {
						if _, hasADBDeviceInfo := target.Structured["device_info"]; hasADBDeviceInfo && target.Source == "adb" {
							continue
						}
					}
					if prev, exists := target.Structured[k]; exists {
						target.Stats.TotalBytes -= prev.Size
					}
					target.Structured[k] = ref
					target.Stats.TotalBytes += ref.Size
				}
				if err := r.WriteSnapshot(target); err != nil {
					return nil, err
				}
				s.Committed = true
				return target, nil
			}
		}
	}

	return s.buildAndWriteSnapshotLocked(r, tags, false, "")
}

// CommitIncomplete persists a partial snapshot marked as incomplete/interrupted when a
// wireless session times out or disconnects before committing.
func (s *Session) CommitIncomplete(r *repo.Repo, reason string) (*repo.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.Committed || (len(s.Files) == 0 && len(s.Structured) == 0) {
		return nil, nil
	}
	return s.buildAndWriteSnapshotLocked(r, []string{"android-companion", "interrupted"}, true, reason)
}

func (s *Session) buildAndWriteSnapshotLocked(r *repo.Repo, tags []string, incomplete bool, interruptReason string) (*repo.Snapshot, error) {
	mergedFiles := make(map[string]repo.FileEntry, len(s.Files))
	inheritedSandbox := make(map[string]bool)
	for p, entry := range s.Files {
		mergedFiles[p] = entry
	}
	// Preserve Android/data and Android/obb entries from the baseline when a non-interrupted
	// wireless session commits files, since non-root Android apps cannot read those sandbox dirs.
	if !incomplete && len(s.Files) > 0 {
		for p, prev := range s.BaselineFiles {
			if _, present := mergedFiles[p]; present {
				continue
			}
			if isAndroidSandboxPath(p) {
				mergedFiles[p] = prev
				inheritedSandbox[p] = true
			}
		}
	}

	paths := make([]string, 0, len(mergedFiles))
	for p := range mergedFiles {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	files := make([]repo.FileEntry, 0, len(paths))
	var stats repo.SnapshotStats
	seenNew := make(map[string]struct{})

	countChunk := func(id string) {
		if _, counted := seenNew[id]; counted {
			stats.ReusedChunks++
			return
		}
		loc, seq, ok := r.ChunkMeta(id)
		if ok && seq > s.StartChunkSeq {
			seenNew[id] = struct{}{}
			stats.NewChunks++
			stats.UploadedBytes += int64(loc.RawSize)
			stats.StoredBytes += int64(loc.SealedLen)
		} else {
			stats.ReusedChunks++
		}
	}

	for _, p := range paths {
		entry := mergedFiles[p]
		files = append(files, entry)
		stats.TotalFiles++
		stats.TotalBytes += entry.Size

		if s.Unchanged[p] || inheritedSandbox[p] {
			stats.UnchangedFiles++
			stats.ReusedChunks += len(entry.Chunks)
			continue
		}

		stats.ChangedFiles++
		for _, ch := range entry.Chunks {
			countChunk(ch)
		}
	}

	var structuredCopy map[string]repo.BlobRef
	if len(s.Structured) > 0 || (!incomplete && len(s.BaselineStructured) > 0) {
		structuredCopy = make(map[string]repo.BlobRef, len(s.Structured)+len(s.BaselineStructured))
		if !incomplete {
			for k, ref := range s.BaselineStructured {
				if k == "device_info" {
					continue
				}
				structuredCopy[k] = ref
			}
		}
		for k, ref := range s.Structured {
			structuredCopy[k] = ref
		}
		kinds := make([]string, 0, len(structuredCopy))
		for k := range structuredCopy {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		for _, k := range kinds {
			ref := structuredCopy[k]
			stats.TotalBytes += ref.Size
			for _, ch := range ref.Chunks {
				countChunk(ch)
			}
		}
	}

	var homescreenCopy []repo.HomescreenPage
	if !incomplete && len(s.BaselineHomescreenPages) > 0 {
		homescreenCopy = make([]repo.HomescreenPage, 0, len(s.BaselineHomescreenPages))
		for _, page := range s.BaselineHomescreenPages {
			cp := page
			if len(page.Chunks) > 0 {
				cp.Chunks = append([]string(nil), page.Chunks...)
			}
			homescreenCopy = append(homescreenCopy, cp)
			stats.TotalBytes += cp.Size
			for _, ch := range cp.Chunks {
				countChunk(ch)
			}
		}
	}

	if stats.TotalBytes >= stats.UploadedBytes {
		stats.DedupSavedBytes = stats.TotalBytes - stats.UploadedBytes
	}
	stats.DurationMs = time.Since(s.StartedAt).Milliseconds()

	var cleanTags []string
	for _, t := range tags {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			cleanTags = append(cleanTags, trimmed)
		}
	}

	snap := &repo.Snapshot{
		ParentID:        s.BaselineID,
		DeviceID:        s.DeviceID,
		DeviceModel:     s.DeviceModel,
		Source:          "protocol-v1",
		CreatedAt:       time.Now().UTC(),
		Files:           files,
		Structured:      structuredCopy,
		HomescreenPages: homescreenCopy,
		Stats:           stats,
		Tags:            cleanTags,
		Incomplete:      incomplete,
		InterruptReason: interruptReason,
	}

	if err := r.WriteSnapshot(snap); err != nil {
		return nil, err
	}
	s.Committed = true
	return snap, nil
}

func isAndroidSandboxPath(relPath string) bool {
	lower := strings.ToLower(strings.Trim(strings.TrimSpace(relPath), "/"))
	return lower == "android/data" ||
		strings.HasPrefix(lower, "android/data/") ||
		lower == "android/obb" ||
		strings.HasPrefix(lower, "android/obb/")
}

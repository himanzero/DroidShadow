package repo

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"droidshadow/server/internal/chunker"
	"droidshadow/server/internal/crypto"

	"github.com/klauspost/compress/zstd"
	"lukechampine.com/blake3"
)

const (
	packMagic      = "DSCK"
	packHeaderSize = 4 + 32 + 4

	chunkFlagRaw  byte = 0x00
	chunkFlagZstd byte = 0x01
)

var (
	// ErrRepoExists is returned when Init is called on an already initialized directory.
	ErrRepoExists = errors.New("repo: repository already exists")
	// ErrChunkNotFound is returned when a requested chunk is missing from the index.
	ErrChunkNotFound = errors.New("repo: chunk not found")
	// ErrSnapshotNotFound is returned when a requested snapshot does not exist.
	ErrSnapshotNotFound = errors.New("repo: snapshot not found")
	// ErrCorruptData is returned when pack headers, hashes, or content hashes fail verification.
	ErrCorruptData = errors.New("repo: corrupt chunk or snapshot data")
)

// InitOptions configures a newly initialized repository.
type InitOptions struct {
	Chunker     chunker.Config
	MaxPackSize int64
	KDFParams   *crypto.KDFParams
}

// Repo manages encrypted chunk packs, deduplication index, and snapshots.
type Repo struct {
	root      string
	cfg       RepoConfig
	masterKey []byte
	chunker   *chunker.Chunker
	index     *ChunkIndex

	zstdEnc *zstd.Encoder
	zstdDec *zstd.Decoder

	packMu         sync.Mutex
	activePack     *os.File
	activePackID   string
	activePackSize int64
	nextPackSeq    int
}

// Init creates a new encrypted repository at root and returns an opened *Repo.
func Init(root, password string, opts *InitOptions) (*Repo, error) {
	if root == "" {
		return nil, errors.New("repo: empty root path")
	}
	cfgPath := filepath.Join(root, "config.json")
	if _, err := os.Stat(cfgPath); err == nil {
		return nil, ErrRepoExists
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("repo: stat config: %w", err)
	}

	chunkCfg := chunker.DefaultConfig()
	maxPackSize := DefaultMaxPackSize
	var kdfParams crypto.KDFParams

	if opts != nil {
		if opts.Chunker != (chunker.Config{}) {
			chunkCfg = opts.Chunker
		}
		if opts.MaxPackSize > 0 {
			maxPackSize = opts.MaxPackSize
		}
		if opts.KDFParams != nil {
			kdfParams = *opts.KDFParams
		}
	}
	if len(kdfParams.Salt) == 0 {
		var err error
		kdfParams, err = crypto.DefaultKDFParams()
		if err != nil {
			return nil, err
		}
	}

	chk, err := chunker.New(chunkCfg)
	if err != nil {
		return nil, err
	}

	repoID, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	masterKey, err := crypto.GenerateMasterKey()
	if err != nil {
		return nil, err
	}
	wrapped, err := crypto.WrapMasterKey(masterKey, password, repoID, kdfParams)
	if err != nil {
		return nil, err
	}

	for _, sub := range []string{"keys", "index", "data", "snapshots"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o700); err != nil {
			return nil, fmt.Errorf("repo: create directory %s: %w", sub, err)
		}
	}

	cfg := RepoConfig{
		Version:     RepoFormatVersion,
		RepoID:      repoID,
		CreatedAt:   time.Now().UTC(),
		Chunker:     chunkCfg,
		MaxPackSize: maxPackSize,
	}
	if err := writeJSONAtomic(filepath.Join(root, "keys", "master.json"), wrapped); err != nil {
		return nil, fmt.Errorf("repo: write master key: %w", err)
	}
	if err := writeJSONAtomic(cfgPath, cfg); err != nil {
		return nil, fmt.Errorf("repo: write config: %w", err)
	}

	return openWithKey(root, cfg, chk, masterKey)
}

// Open unlocks and opens an existing repository at root.
func Open(root, password string) (*Repo, error) {
	cfgRaw, err := os.ReadFile(filepath.Join(root, "config.json"))
	if err != nil {
		return nil, fmt.Errorf("repo: read config: %w", err)
	}
	var cfg RepoConfig
	if err := json.Unmarshal(cfgRaw, &cfg); err != nil {
		return nil, fmt.Errorf("repo: decode config: %w", err)
	}
	if cfg.Version != RepoFormatVersion {
		return nil, fmt.Errorf("repo: unsupported version %d", cfg.Version)
	}
	if cfg.MaxPackSize <= 0 {
		cfg.MaxPackSize = DefaultMaxPackSize
	}

	chk, err := chunker.New(cfg.Chunker)
	if err != nil {
		return nil, err
	}

	keyRaw, err := os.ReadFile(filepath.Join(root, "keys", "master.json"))
	if err != nil {
		return nil, fmt.Errorf("repo: read master key: %w", err)
	}
	var wk crypto.WrappedKey
	if err := json.Unmarshal(keyRaw, &wk); err != nil {
		return nil, fmt.Errorf("repo: decode master key: %w", err)
	}
	masterKey, err := crypto.UnwrapMasterKey(&wk, password)
	if err != nil {
		return nil, err
	}

	return openWithKey(root, cfg, chk, masterKey)
}

func openWithKey(root string, cfg RepoConfig, chk *chunker.Chunker, masterKey []byte) (*Repo, error) {
	idx, err := LoadIndex(filepath.Join(root, "index", "chunks.idx"))
	if err != nil {
		return nil, err
	}

	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		_ = idx.Close()
		return nil, fmt.Errorf("repo: init zstd encoder: %w", err)
	}
	dec, err := zstd.NewReader(nil)
	if err != nil {
		_ = enc.Close()
		_ = idx.Close()
		return nil, fmt.Errorf("repo: init zstd decoder: %w", err)
	}

	nextSeq, err := scanNextPackSeq(filepath.Join(root, "data"))
	if err != nil {
		dec.Close()
		_ = enc.Close()
		_ = idx.Close()
		return nil, err
	}

	return &Repo{
		root:        root,
		cfg:         cfg,
		masterKey:   masterKey,
		chunker:     chk,
		index:       idx,
		zstdEnc:     enc,
		zstdDec:     dec,
		nextPackSeq: nextSeq,
	}, nil
}

// Close releases open pack files, the index handle, and compression codecs.
func (r *Repo) Close() error {
	r.packMu.Lock()
	var packErr error
	if r.activePack != nil {
		packErr = r.activePack.Close()
		r.activePack = nil
	}
	r.packMu.Unlock()

	idxErr := r.index.Close()
	if r.zstdEnc != nil {
		_ = r.zstdEnc.Close()
	}
	if r.zstdDec != nil {
		r.zstdDec.Close()
	}

	return errors.Join(packErr, idxErr)
}

// RepoID returns the unique repository identifier.
func (r *Repo) RepoID() string {
	return r.cfg.RepoID
}

// Config returns a copy of the repository configuration.
func (r *Repo) Config() RepoConfig {
	return r.cfg
}

// Chunker returns the repository's configured FastCDC chunker.
func (r *Repo) Chunker() *chunker.Chunker {
	return r.chunker
}

// ChunkCount returns the number of deduplicated chunks currently stored.
func (r *Repo) ChunkCount() int {
	return r.index.Count()
}

// ChunkSeq returns the current monotonic chunk insertion sequence number.
func (r *Repo) ChunkSeq() uint64 {
	return r.index.CurrentSeq()
}

// ChunkMeta returns the stored location and insertion sequence number for hashHex.
func (r *Repo) ChunkMeta(hashHex string) (ChunkLoc, uint64, bool) {
	return r.index.GetWithSeq(strings.ToLower(hashHex))
}

// HasChunk reports whether a chunk hash is already stored.
func (r *Repo) HasChunk(hashHex string) bool {
	return r.index.Has(strings.ToLower(hashHex))
}

// HasChunks filters hashes and returns the subset missing from the repository.
func (r *Repo) HasChunks(hashes []string) []string {
	normalized := make([]string, len(hashes))
	for i, h := range hashes {
		normalized[i] = strings.ToLower(h)
	}
	return r.index.HasBatch(normalized)
}

// PutChunk deduplicates, optionally compresses, encrypts, and appends a chunk to a pack file.
// It returns stored=true if the chunk was newly written, or stored=false if deduplicated.
func (r *Repo) PutChunk(expectedHash string, raw []byte) (stored bool, storedSize int, err error) {
	sum := blake3.Sum256(raw)
	actualHex := hex.EncodeToString(sum[:])

	if expectedHash != "" && !strings.EqualFold(expectedHash, actualHex) {
		return false, 0, fmt.Errorf("%w: chunk hash mismatch: expected %s, got %s", ErrCorruptData, expectedHash, actualHex)
	}

	if r.index.Has(actualHex) {
		return false, 0, nil
	}

	// Compress and encrypt outside packMu to maximize concurrency across chunks.
	compressed := r.zstdEnc.EncodeAll(raw, make([]byte, 0, len(raw)))
	isCompressed := len(compressed) < len(raw)

	var framed []byte
	if isCompressed {
		framed = make([]byte, 1+len(compressed))
		framed[0] = chunkFlagZstd
		copy(framed[1:], compressed)
	} else {
		framed = make([]byte, 1+len(raw))
		framed[0] = chunkFlagRaw
		copy(framed[1:], raw)
	}

	sealed, err := crypto.Seal(r.masterKey, framed, chunkAAD(actualHex))
	if err != nil {
		return false, 0, err
	}

	var header [packHeaderSize]byte
	copy(header[0:4], packMagic)
	copy(header[4:36], sum[:])
	binary.BigEndian.PutUint32(header[36:40], uint32(len(sealed)))

	recordLen := int64(packHeaderSize + len(sealed))

	r.packMu.Lock()
	defer r.packMu.Unlock()

	// Re-check inside lock to avoid duplicate writes under concurrent uploads.
	if r.index.Has(actualHex) {
		return false, 0, nil
	}

	if r.activePack == nil || (r.activePackSize > 0 && r.activePackSize+recordLen > r.cfg.MaxPackSize) {
		if err := r.rotatePackLocked(); err != nil {
			return false, 0, err
		}
	}

	offset := r.activePackSize
	if _, err := r.activePack.Write(header[:]); err != nil {
		return false, 0, fmt.Errorf("repo: write pack header: %w", err)
	}
	if _, err := r.activePack.Write(sealed); err != nil {
		return false, 0, fmt.Errorf("repo: write pack payload: %w", err)
	}
	r.activePackSize += recordLen

	loc := ChunkLoc{
		ID:         actualHex,
		PackID:     r.activePackID,
		Offset:     offset,
		SealedLen:  uint32(len(sealed)),
		RawSize:    uint32(len(raw)),
		Compressed: isCompressed,
	}
	if err := r.index.Put(loc); err != nil {
		return false, 0, err
	}

	return true, len(sealed), nil
}

// GetChunk reads, decrypts, decompresses, and verifies the chunk identified by hashHex.
func (r *Repo) GetChunk(hashHex string) ([]byte, error) {
	norm := strings.ToLower(hashHex)
	loc, ok := r.index.Get(norm)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrChunkNotFound, norm)
	}

	packPath := filepath.Join(r.root, "data", loc.PackID)
	f, err := os.Open(packPath)
	if err != nil {
		return nil, fmt.Errorf("repo: open pack %s: %w", loc.PackID, err)
	}
	defer f.Close()

	record := make([]byte, packHeaderSize+int(loc.SealedLen))
	sr := io.NewSectionReader(f, loc.Offset, int64(len(record)))
	if _, err := io.ReadFull(sr, record); err != nil {
		return nil, fmt.Errorf("repo: read chunk record %s: %w", norm, err)
	}

	if string(record[0:4]) != packMagic {
		return nil, fmt.Errorf("%w: invalid pack magic for chunk %s", ErrCorruptData, norm)
	}
	if hex.EncodeToString(record[4:36]) != norm {
		return nil, fmt.Errorf("%w: pack record hash mismatch for %s", ErrCorruptData, norm)
	}
	sealedLen := binary.BigEndian.Uint32(record[36:40])
	if sealedLen != loc.SealedLen {
		return nil, fmt.Errorf("%w: pack record length mismatch for %s", ErrCorruptData, norm)
	}

	framed, err := crypto.Open(r.masterKey, record[packHeaderSize:], chunkAAD(norm))
	if err != nil {
		return nil, err
	}
	if len(framed) < 1 {
		return nil, fmt.Errorf("%w: empty framed chunk %s", ErrCorruptData, norm)
	}

	var plaintext []byte
	switch framed[0] {
	case chunkFlagRaw:
		plaintext = framed[1:]
	case chunkFlagZstd:
		plaintext, err = r.zstdDec.DecodeAll(framed[1:], make([]byte, 0, loc.RawSize))
		if err != nil {
			return nil, fmt.Errorf("%w: zstd decode %s: %v", ErrCorruptData, norm, err)
		}
	default:
		return nil, fmt.Errorf("%w: unknown framing flag %d for %s", ErrCorruptData, framed[0], norm)
	}

	sum := blake3.Sum256(plaintext)
	if hex.EncodeToString(sum[:]) != norm {
		return nil, fmt.Errorf("%w: plaintext hash mismatch for %s", ErrCorruptData, norm)
	}

	return plaintext, nil
}

// StreamResult summarizes the chunks and deduplication stats produced by PutStream.
type StreamResult struct {
	Chunks        []string
	ContentHash   string
	TotalBytes    int64
	NewChunks     int
	ReusedChunks  int
	UploadedBytes int64
	StoredBytes   int64
}

// PutStream chunks src using FastCDC, hashes the full stream, and stores missing chunks.
func (r *Repo) PutStream(src io.Reader) (StreamResult, error) {
	streamHasher := blake3.New(32, nil)
	tr := io.TeeReader(src, streamHasher)

	var res StreamResult
	err := r.chunker.Split(tr, func(chunk []byte) error {
		sum := blake3.Sum256(chunk)
		id := hex.EncodeToString(sum[:])

		stored, storedSize, err := r.PutChunk(id, chunk)
		if err != nil {
			return err
		}

		res.Chunks = append(res.Chunks, id)
		res.TotalBytes += int64(len(chunk))
		if stored {
			res.NewChunks++
			res.UploadedBytes += int64(len(chunk))
			res.StoredBytes += int64(storedSize)
		} else {
			res.ReusedChunks++
		}
		return nil
	})
	if err != nil {
		return StreamResult{}, err
	}

	res.ContentHash = hex.EncodeToString(streamHasher.Sum(nil))
	return res, nil
}

// WriteSnapshot encrypts and persists snap atomically into snapshots/<id>.snap.
func (r *Repo) WriteSnapshot(snap *Snapshot) error {
	if snap == nil {
		return errors.New("repo: nil snapshot")
	}
	if snap.CreatedAt.IsZero() {
		snap.CreatedAt = time.Now().UTC()
	}
	if snap.ID == "" {
		suffix, err := randomHex(4)
		if err != nil {
			return err
		}
		snap.ID = fmt.Sprintf("%s-%s", snap.CreatedAt.UTC().Format("20060102T150405Z"), suffix)
	}
	if !isSafeID(snap.ID) {
		return fmt.Errorf("repo: invalid snapshot id %q", snap.ID)
	}

	raw, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("repo: marshal snapshot: %w", err)
	}
	sealed, err := crypto.Seal(r.masterKey, raw, snapshotAAD(snap.ID))
	if err != nil {
		return err
	}

	target := filepath.Join(r.root, "snapshots", snap.ID+".snap")
	return writeBytesAtomic(target, sealed)
}

// GetSnapshot loads and decrypts a snapshot by ID, or "latest" for the most recent complete snapshot.
func (r *Repo) GetSnapshot(id string) (*Snapshot, error) {
	if id == "latest" {
		snaps, err := r.ListSnapshots()
		if err != nil {
			return nil, err
		}
		for _, s := range snaps {
			if !s.Incomplete {
				return s, nil
			}
		}
		return nil, ErrSnapshotNotFound
	}
	if !isSafeID(id) {
		return nil, fmt.Errorf("repo: invalid snapshot id %q", id)
	}

	path := filepath.Join(r.root, "snapshots", id+".snap")
	sealed, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrSnapshotNotFound, id)
		}
		return nil, fmt.Errorf("repo: read snapshot %s: %w", id, err)
	}

	raw, err := crypto.Open(r.masterKey, sealed, snapshotAAD(id))
	if err != nil {
		return nil, err
	}

	var snap Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("repo: decode snapshot %s: %w", id, err)
	}
	return &snap, nil
}

// ListSnapshotIDs returns snapshot IDs sorted descending by ID (newest-first for
// UTC timestamp-prefixed IDs) without decrypting or parsing snapshot payloads.
func (r *Repo) ListSnapshotIDs() ([]string, error) {
	dir := filepath.Join(r.root, "snapshots")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("repo: list snapshots: %w", err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".snap") {
			continue
		}
		ids = append(ids, strings.TrimSuffix(entry.Name(), ".snap"))
	}
	sort.Slice(ids, func(i, j int) bool {
		return ids[i] > ids[j]
	})
	return ids, nil
}

// ListSnapshots returns all snapshots sorted newest-first by CreatedAt.
// SnapshotCount returns the number of snapshot manifest files without decrypting them.
func (r *Repo) SnapshotCount() (int, error) {
	dir := filepath.Join(r.root, "snapshots")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, fmt.Errorf("repo: count snapshots: %w", err)
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".snap") {
			count++
		}
	}
	return count, nil
}

func (r *Repo) ListSnapshots() ([]*Snapshot, error) {
	dir := filepath.Join(r.root, "snapshots")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("repo: list snapshots: %w", err)
	}

	snaps := make([]*Snapshot, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".snap") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".snap")
		snap, err := r.GetSnapshot(id)
		if err != nil {
			return nil, err
		}
		snaps = append(snaps, snap)
	}

	sort.Slice(snaps, func(i, j int) bool {
		if snaps[i].CreatedAt.Equal(snaps[j].CreatedAt) {
			return snaps[i].ID > snaps[j].ID
		}
		return snaps[i].CreatedAt.After(snaps[j].CreatedAt)
	})
	return snaps, nil
}

// ReadChunksTo reconstructs an ordered chunk slice into w and optionally verifies expectedContentHash.
func (r *Repo) ReadChunksTo(chunks []string, expectedContentHash string, w io.Writer) error {
	var hasher *blake3.Hasher
	if expectedContentHash != "" {
		hasher = blake3.New(32, nil)
	}

	for _, id := range chunks {
		data, err := r.GetChunk(id)
		if err != nil {
			return err
		}
		if hasher != nil {
			_, _ = hasher.Write(data)
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}

	if hasher != nil {
		actual := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(actual, expectedContentHash) {
			return fmt.Errorf("%w: content hash mismatch: expected %s, got %s", ErrCorruptData, expectedContentHash, actual)
		}
	}
	return nil
}

// ReadFileTo streams the plaintext content of entry into w and verifies ContentHash if set.
func (r *Repo) ReadFileTo(entry FileEntry, w io.Writer) error {
	return r.ReadChunksTo(entry.Chunks, entry.ContentHash, w)
}

func (r *Repo) rotatePackLocked() error {
	if r.activePack != nil {
		if err := r.activePack.Close(); err != nil {
			return fmt.Errorf("repo: close pack %s: %w", r.activePackID, err)
		}
		r.activePack = nil
	}

	packID := fmt.Sprintf("pack-%08d.pack", r.nextPackSeq)
	r.nextPackSeq++

	packPath := filepath.Join(r.root, "data", packID)
	f, err := os.OpenFile(packPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("repo: create pack %s: %w", packID, err)
	}

	r.activePack = f
	r.activePackID = packID
	r.activePackSize = 0
	return nil
}

func scanNextPackSeq(dataDir string) (int, error) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return 1, fmt.Errorf("repo: scan data dir: %w", err)
	}
	maxSeq := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "pack-") && strings.HasSuffix(name, ".pack") {
			numStr := strings.TrimSuffix(strings.TrimPrefix(name, "pack-"), ".pack")
			if seq, err := strconv.Atoi(numStr); err == nil && seq > maxSeq {
				maxSeq = seq
			}
		}
	}
	return maxSeq + 1, nil
}

func writeJSONAtomic(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return writeBytesAtomic(path, raw)
}

func writeBytesAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func randomHex(byteLen int) (string, error) {
	b := make([]byte, byteLen)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func chunkAAD(hashHex string) []byte {
	return []byte("chunk:" + hashHex)
}

func snapshotAAD(id string) []byte {
	return []byte("snapshot:" + id)
}

func isSafeID(id string) bool {
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return false
	}
	return true
}

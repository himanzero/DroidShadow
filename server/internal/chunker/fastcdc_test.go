package chunker

import (
	"bytes"
	"encoding/hex"
	"math/rand"
	"testing"
	"testing/iotest"

	"lukechampine.com/blake3"
)

func TestNewValidation(t *testing.T) {
	valid := DefaultConfig()
	if _, err := New(valid); err != nil {
		t.Fatalf("expected default config to be valid, got: %v", err)
	}

	invalidCases := []struct {
		name string
		cfg  Config
	}{
		{"min too small", Config{MinSize: 32, AvgSize: 1024, MaxSize: 4096}},
		{"min >= avg", Config{MinSize: 1024, AvgSize: 1024, MaxSize: 4096}},
		{"avg >= max", Config{MinSize: 512, AvgSize: 4096, MaxSize: 4096}},
		{"avg not power of 2", Config{MinSize: 512, AvgSize: 3000, MaxSize: 8192}},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.cfg); err == nil {
				t.Fatalf("expected error for %s (%+v), got nil", tc.name, tc.cfg)
			}
		})
	}
}

func TestSmallAndExactInputs(t *testing.T) {
	c, err := New(Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	// Empty input emits zero chunks.
	var count int
	if err := c.Split(bytes.NewReader(nil), func(chunk []byte) error {
		count++
		return nil
	}); err != nil {
		t.Fatalf("Split empty failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 chunks for empty input, got %d", count)
	}

	// Input smaller than MinSize emits 1 exact chunk.
	small := makeDeterministicBytes(1500, 1)
	chunks := collectChunks(t, c, bytes.NewReader(small))
	if len(chunks) != 1 || !bytes.Equal(chunks[0], small) {
		t.Fatalf("small input mismatch: got %d chunks", len(chunks))
	}

	// Input exactly MinSize emits 1 exact chunk.
	exact := makeDeterministicBytes(4096, 2)
	chunks = collectChunks(t, c, bytes.NewReader(exact))
	if len(chunks) != 1 || !bytes.Equal(chunks[0], exact) {
		t.Fatalf("exact min input mismatch: got %d chunks", len(chunks))
	}
}

func TestReassemblyBoundsAndReaderInvariance(t *testing.T) {
	cfg := Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768}
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	data := makeDeterministicBytes(256*1024+137, 42)
	chunksFull := collectChunks(t, c, bytes.NewReader(data))
	chunksOneByte := collectChunks(t, c, iotest.OneByteReader(bytes.NewReader(data)))

	if len(chunksFull) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunksFull))
	}
	if len(chunksFull) != len(chunksOneByte) {
		t.Fatalf("chunk count mismatch between full and 1-byte reader: %d vs %d", len(chunksFull), len(chunksOneByte))
	}

	var reassembled bytes.Buffer
	for i, ch := range chunksFull {
		if i < len(chunksFull)-1 {
			if len(ch) < cfg.MinSize || len(ch) > cfg.MaxSize {
				t.Fatalf("chunk %d length %d out of bounds [%d, %d]", i, len(ch), cfg.MinSize, cfg.MaxSize)
			}
		}
		if chunkHash(ch) != chunkHash(chunksOneByte[i]) {
			t.Fatalf("chunk %d hash mismatch under OneByteReader", i)
		}
		reassembled.Write(ch)
	}

	if !bytes.Equal(reassembled.Bytes(), data) {
		t.Fatalf("reassembled data does not match original")
	}
}

func TestShiftInvariance(t *testing.T) {
	cfg := Config{MinSize: 4096, AvgSize: 8192, MaxSize: 32768}
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	original := makeDeterministicBytes(512*1024, 99)
	insertion := makeDeterministicBytes(137, 777)

	const insertOffset = 1000
	modified := make([]byte, 0, len(original)+len(insertion))
	modified = append(modified, original[:insertOffset]...)
	modified = append(modified, insertion...)
	modified = append(modified, original[insertOffset:]...)

	origChunks := collectChunks(t, c, bytes.NewReader(original))
	modChunks := collectChunks(t, c, bytes.NewReader(modified))

	origSet := make(map[string]struct{}, len(origChunks))
	for _, ch := range origChunks {
		origSet[chunkHash(ch)] = struct{}{}
	}

	reused := 0
	for _, ch := range modChunks {
		if _, ok := origSet[chunkHash(ch)]; ok {
			reused++
		}
	}

	reuseRatio := float64(reused) / float64(len(modChunks))
	t.Logf("shift invariance: %d/%d chunks reused (%.2f%%)", reused, len(modChunks), reuseRatio*100)
	if reuseRatio <= 0.80 {
		t.Fatalf("expected > 80%% chunk reuse after insertion, got %.2f%%", reuseRatio*100)
	}
}

func collectChunks(t *testing.T, c *Chunker, r interface{ Read([]byte) (int, error) }) [][]byte {
	t.Helper()
	var out [][]byte
	if err := c.Split(r, func(chunk []byte) error {
		cp := make([]byte, len(chunk))
		copy(cp, chunk)
		out = append(out, cp)
		return nil
	}); err != nil {
		t.Fatalf("Split failed: %v", err)
	}
	return out
}

func makeDeterministicBytes(size int, seed int64) []byte {
	rng := rand.New(rand.NewSource(seed))
	buf := make([]byte, size)
	_, _ = rng.Read(buf)
	return buf
}

func chunkHash(b []byte) string {
	sum := blake3.Sum256(b)
	return hex.EncodeToString(sum[:])
}

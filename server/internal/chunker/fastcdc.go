// Package chunker implements deterministic FastCDC content-defined chunking.
package chunker

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
)

const (
	// DefaultMinSize is the default minimum chunk size (512 KiB).
	DefaultMinSize = 512 * 1024
	// DefaultAvgSize is the default target average chunk size (1 MiB).
	DefaultAvgSize = 1024 * 1024
	// DefaultMaxSize is the default maximum chunk size (4 MiB).
	DefaultMaxSize = 4 * 1024 * 1024

	// GearSeed is the fixed v1 seed used to derive the deterministic 256-entry Gear table
	// (preserved for backward compatibility with existing vaults).
	GearSeed = "driodshadow-fastcdc-gear-v1"

	gearWarmupBytes = 64
)

var gearTable [256]uint64

func init() {
	for i := 0; i < 256; i++ {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", GearSeed, i)))
		gearTable[i] = binary.BigEndian.Uint64(sum[:8])
	}
}

// Config configures the FastCDC chunker boundaries.
type Config struct {
	MinSize int `json:"min_size"`
	AvgSize int `json:"avg_size"`
	MaxSize int `json:"max_size"`
}

// DefaultConfig returns the standard DroidShadow FastCDC configuration (512K / 1M / 4M).
func DefaultConfig() Config {
	return Config{
		MinSize: DefaultMinSize,
		AvgSize: DefaultAvgSize,
		MaxSize: DefaultMaxSize,
	}
}

// Chunker splits byte streams into content-defined chunks using normalized FastCDC.
type Chunker struct {
	cfg   Config
	maskS uint64
	maskL uint64
}

// New validates cfg and constructs a deterministic Chunker.
func New(cfg Config) (*Chunker, error) {
	if cfg.MinSize < gearWarmupBytes {
		return nil, fmt.Errorf("chunker: min_size (%d) must be >= %d", cfg.MinSize, gearWarmupBytes)
	}
	if cfg.MinSize >= cfg.AvgSize {
		return nil, fmt.Errorf("chunker: min_size (%d) must be < avg_size (%d)", cfg.MinSize, cfg.AvgSize)
	}
	if cfg.AvgSize >= cfg.MaxSize {
		return nil, fmt.Errorf("chunker: avg_size (%d) must be < max_size (%d)", cfg.AvgSize, cfg.MaxSize)
	}
	if cfg.AvgSize&(cfg.AvgSize-1) != 0 {
		return nil, fmt.Errorf("chunker: avg_size (%d) must be a power of 2", cfg.AvgSize)
	}

	avgBits := bits.TrailingZeros(uint(cfg.AvgSize))
	if avgBits < 6 || avgBits > 30 {
		return nil, fmt.Errorf("chunker: avg_size log2 (%d) out of supported range [6, 30]", avgBits)
	}

	// Normalized chunking uses tighter maskS below AvgSize and looser maskL above AvgSize.
	// Using upper bits retains the 64-byte sliding history of (fp << 1) + gearTable[b].
	maskS := (^uint64(0)) << (64 - (avgBits + 1))
	maskL := (^uint64(0)) << (64 - (avgBits - 1))

	return &Chunker{
		cfg:   cfg,
		maskS: maskS,
		maskL: maskL,
	}, nil
}

// Config returns the chunker configuration.
func (c *Chunker) Config() Config {
	return c.cfg
}

// CutPoint finds the next chunk boundary offset within buf (1 <= cut <= min(len(buf), MaxSize)).
// For an empty buffer, it returns 0.
func (c *Chunker) CutPoint(buf []byte) int {
	n := len(buf)
	if n <= c.cfg.MinSize {
		return n
	}

	maxLen := n
	if maxLen > c.cfg.MaxSize {
		maxLen = c.cfg.MaxSize
	}
	normalSize := maxLen
	if normalSize > c.cfg.AvgSize {
		normalSize = c.cfg.AvgSize
	}

	var fp uint64
	for i := c.cfg.MinSize - gearWarmupBytes; i < c.cfg.MinSize; i++ {
		fp = (fp << 1) + gearTable[buf[i]]
	}

	for i := c.cfg.MinSize; i < normalSize; i++ {
		fp = (fp << 1) + gearTable[buf[i]]
		if (fp & c.maskS) == 0 {
			return i + 1
		}
	}

	for i := normalSize; i < maxLen; i++ {
		fp = (fp << 1) + gearTable[buf[i]]
		if (fp & c.maskL) == 0 {
			return i + 1
		}
	}

	return maxLen
}

// Split reads r completely and invokes fn with each chunk in order.
// The chunk slice passed to fn is backed by an internal buffer and is only valid until fn returns.
func (c *Chunker) Split(r io.Reader, fn func(chunk []byte) error) error {
	buf := make([]byte, c.cfg.MaxSize)
	n := 0
	eof := false

	for {
		for n < len(buf) && !eof {
			readN, err := r.Read(buf[n:])
			if readN > 0 {
				n += readN
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					eof = true
				} else {
					return err
				}
			}
		}

		if n == 0 {
			return nil
		}

		cut := c.CutPoint(buf[:n])
		if err := fn(buf[:cut]); err != nil {
			return err
		}

		copy(buf, buf[cut:n])
		n -= cut
	}
}

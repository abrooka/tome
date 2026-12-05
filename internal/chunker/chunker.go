package chunker

import (
	"fmt"
	"io"
	"math/bits"
	"os"

	"github.com/abrooka/tome/internal/hash"
)

// Chunker identifiers recorded per file.
const (
	Fixed   = "fixed"
	FastCDC = "fastcdc"
)

// Valid reports whether name is a chunker this build can write.
func Valid(name string) bool {
	return name == Fixed || name == FastCDC
}

// Chunk is one piece of a chunked file.
type Chunk struct {
	Hash string
	Size int64
}

// SplitFile splits a file into fixed-size chunks.
func SplitFile(path string, chunkSize int64) ([]Chunk, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return Split(f, chunkSize)
}

// Split reads r and returns fixed-size chunks in order.
func Split(r io.Reader, chunkSize int64) ([]Chunk, error) {
	return SplitWith(r, Fixed, chunkSize)
}

// SplitWith reads r and returns chunks produced by the named chunker.
func SplitWith(r io.Reader, algorithm string, chunkSize int64) ([]Chunk, error) {
	var chunks []Chunk
	err := Iterate(r, algorithm, chunkSize, func(data []byte) error {
		chunks = append(chunks, Chunk{Hash: hash.Bytes(data), Size: int64(len(data))})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return chunks, nil
}

// Iterate hands each chunk of r to fn in order. The slice is only valid for
// the duration of the call. chunkSize is the fixed size for Fixed and the
// target average size for FastCDC.
func Iterate(r io.Reader, algorithm string, chunkSize int64, fn func([]byte) error) error {
	if chunkSize <= 0 {
		return fmt.Errorf("chunk size must be positive")
	}
	switch algorithm {
	case Fixed:
		return iterateFixed(r, chunkSize, fn)
	case FastCDC:
		return iterateCDC(r, chunkSize, fn)
	default:
		return fmt.Errorf("unknown chunker %q", algorithm)
	}
}

func iterateFixed(r io.Reader, chunkSize int64, fn func([]byte) error) error {
	buf := make([]byte, chunkSize)
	for {
		n, err := io.ReadFull(r, buf)
		if n > 0 {
			if err := fn(buf[:n]); err != nil {
				return err
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// fastCDC bounds relative to the target size. They are fixed so a file's
// chunk boundaries depend only on its content and chunk_size.
const (
	cdcMinDiv = 4
	cdcMaxMul = 4
)

func iterateCDC(r io.Reader, target int64, fn func([]byte) error) error {
	minSize := target / cdcMinDiv
	if minSize < 1 {
		minSize = 1
	}
	maxSize := target * cdcMaxMul
	if maxSize < minSize {
		maxSize = minSize
	}
	// With a mask of b low bits, boundaries occur about every 2^b bytes.
	mask := uint64(1)<<uint(bits.Len64(uint64(target))) - 1
	if mask == 0 {
		mask = 1
	}

	var (
		current = make([]byte, 0, maxSize)
		sum     uint64
		readBuf = make([]byte, 64<<10)
	)
	flush := func() error {
		if len(current) == 0 {
			return nil
		}
		if err := fn(current); err != nil {
			return err
		}
		current = current[:0]
		sum = 0
		return nil
	}

	for {
		n, err := r.Read(readBuf)
		for _, b := range readBuf[:n] {
			current = append(current, b)
			sum = sum<<1 + gear[b]
			if int64(len(current)) < minSize {
				continue
			}
			if int64(len(current)) < maxSize && sum&mask != 0 {
				continue
			}
			if err := flush(); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return flush()
		}
		if err != nil {
			return err
		}
	}
}

// gear is the fixed byte table of the gear rolling hash.
var gear [256]uint64

func init() {
	x := uint64(0x9E3779B97F4A7C15)
	for i := range gear {
		x += 0x9E3779B97F4A7C15
		z := x
		z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
		z = (z ^ (z >> 27)) * 0x94D049BB133111EB
		gear[i] = z ^ (z >> 31)
	}
}

// Assemble writes chunks in order, verifying each chunk hash and size.
func Assemble(w io.Writer, chunks []Chunk, fetch func(hash string) (io.ReadCloser, error)) (int64, error) {
	var total int64
	for i, c := range chunks {
		rc, err := fetch(c.Hash)
		if err != nil {
			return total, fmt.Errorf("chunk %d: %w", i, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, c.Size+1))
		closeErr := rc.Close()
		if readErr != nil {
			return total, fmt.Errorf("chunk %d: %w", i, readErr)
		}
		if closeErr != nil {
			return total, fmt.Errorf("chunk %d: %w", i, closeErr)
		}
		if int64(len(data)) != c.Size {
			return total, fmt.Errorf("chunk %d: size %d, want %d", i, len(data), c.Size)
		}
		if got := hash.Bytes(data); got != c.Hash {
			return total, fmt.Errorf("chunk %d: hash %s, want %s", i, got, c.Hash)
		}
		if _, err := w.Write(data); err != nil {
			return total, err
		}
		total += int64(len(data))
	}
	return total, nil
}

package chunker

import (
	"fmt"
	"io"
	"os"

	"github.com/abrooka/tome/internal/hash"
)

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
	if chunkSize <= 0 {
		return nil, fmt.Errorf("chunk size must be positive")
	}

	buf := make([]byte, chunkSize)
	var chunks []Chunk
	for {
		n, err := io.ReadFull(r, buf)
		if n > 0 {
			chunks = append(chunks, Chunk{Hash: hash.Bytes(buf[:n]), Size: int64(n)})
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return chunks, nil
		}
		if err != nil {
			return nil, err
		}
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

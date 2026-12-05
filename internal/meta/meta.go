// Package meta defines the canonical metadata objects stored by TOME:
// commits, manifests and file indexes.
package meta

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// SchemaVersion is the only canonical object schema this build writes.
const SchemaVersion = 1

type Author struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

type Commit struct {
	Author    Author    `json:"author"`
	CreatedAt time.Time `json:"created_at"`
	Manifest  string    `json:"manifest"`
	Message   string    `json:"message"`
	Parent    string    `json:"parent"`
	Schema    int       `json:"schema"`
}

type Entry struct {
	File  string     `json:"file"`
	Mode  uint32     `json:"mode"`
	MTime *time.Time `json:"mtime"`
	Path  string     `json:"path"`
	Size  int64      `json:"size"`
}

type Manifest struct {
	Entries []Entry `json:"entries"`
	Schema  int     `json:"schema"`
}

type Chunk struct {
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

type FileIndex struct {
	ChunkSize int64   `json:"chunk_size"`
	Chunker   string  `json:"chunker"`
	Chunks    []Chunk `json:"chunks"`
	File      string  `json:"file"`
	Schema    int     `json:"schema"`
	Size      int64   `json:"size"`
}

// Encode returns the canonical bytes and their SHA-256 hex digest.
func (c Commit) Encode() ([]byte, string, error) {
	if err := c.validate(); err != nil {
		return nil, "", err
	}
	c.CreatedAt = c.CreatedAt.UTC()
	return encode(c)
}

// Encode returns the canonical bytes and their SHA-256 hex digest. Entries are
// sorted by path, so input order does not affect the result.
func (m Manifest) Encode() ([]byte, string, error) {
	canonical, err := m.canonical()
	if err != nil {
		return nil, "", err
	}
	return encode(canonical)
}

// Encode returns the canonical bytes and their SHA-256 hex digest.
func (f FileIndex) Encode() ([]byte, string, error) {
	if err := f.validate(); err != nil {
		return nil, "", err
	}
	return encode(f)
}

func (c Commit) validate() error {
	if c.Schema != SchemaVersion {
		return fmt.Errorf("commit schema %d, want %d", c.Schema, SchemaVersion)
	}
	if c.CreatedAt.IsZero() {
		return errors.New("commit created_at is zero")
	}
	if !validHash(c.Manifest) {
		return fmt.Errorf("commit manifest %q is not a sha256 hash", c.Manifest)
	}
	if c.Parent != "" && !validHash(c.Parent) {
		return fmt.Errorf("commit parent %q is not a sha256 hash", c.Parent)
	}
	if strings.TrimSpace(c.Author.Name) == "" {
		return errors.New("commit author name is empty")
	}
	return nil
}

func (m Manifest) canonical() (Manifest, error) {
	if m.Schema != SchemaVersion {
		return Manifest{}, fmt.Errorf("manifest schema %d, want %d", m.Schema, SchemaVersion)
	}

	entries := make([]Entry, len(m.Entries))
	copy(entries, m.Entries)
	for i := range entries {
		if err := entries[i].validate(); err != nil {
			return Manifest{}, fmt.Errorf("entry %q: %w", entries[i].Path, err)
		}
		if entries[i].MTime != nil {
			utc := entries[i].MTime.UTC()
			entries[i].MTime = &utc
		}
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	for i := 1; i < len(entries); i++ {
		if entries[i-1].Path == entries[i].Path {
			return Manifest{}, fmt.Errorf("duplicate manifest path %q", entries[i].Path)
		}
	}

	if entries == nil {
		entries = []Entry{}
	}
	m.Entries = entries
	return m, nil
}

func (e Entry) validate() error {
	if !ValidPath(e.Path) {
		return fmt.Errorf("invalid path %q", e.Path)
	}
	if !validHash(e.File) {
		return fmt.Errorf("file %q is not a sha256 hash", e.File)
	}
	if e.Size < 0 {
		return fmt.Errorf("negative size %d", e.Size)
	}
	if e.Mode > 0o777 {
		return fmt.Errorf("invalid mode %o", e.Mode)
	}
	if e.MTime != nil && e.MTime.IsZero() {
		return errors.New("zero mtime, use nil for unknown")
	}
	return nil
}

func (f FileIndex) validate() error {
	if f.Schema != SchemaVersion {
		return fmt.Errorf("file index schema %d, want %d", f.Schema, SchemaVersion)
	}
	if !validHash(f.File) {
		return fmt.Errorf("file %q is not a sha256 hash", f.File)
	}
	if f.Size < 0 {
		return fmt.Errorf("negative size %d", f.Size)
	}
	if f.Chunker == "" {
		return errors.New("chunker is empty")
	}
	if f.ChunkSize <= 0 {
		return fmt.Errorf("invalid chunk size %d", f.ChunkSize)
	}
	if len(f.Chunks) == 0 {
		return errors.New("file index has no chunks")
	}

	var sum int64
	for i, chunk := range f.Chunks {
		if !validHash(chunk.Hash) {
			return fmt.Errorf("chunk %d: %q is not a sha256 hash", i, chunk.Hash)
		}
		if chunk.Size <= 0 {
			return fmt.Errorf("chunk %d: invalid size %d", i, chunk.Size)
		}
		maxChunk := f.ChunkSize
		if f.Chunker == "fastcdc" {
			maxChunk *= 4
		}
		if chunk.Size > maxChunk {
			return fmt.Errorf("chunk %d: size %d exceeds chunker maximum %d", i, chunk.Size, maxChunk)
		}
		if f.Chunker == "fixed" && i < len(f.Chunks)-1 && chunk.Size != f.ChunkSize {
			return fmt.Errorf("chunk %d: size %d, fixed chunker requires %d", i, chunk.Size, f.ChunkSize)
		}
		if sum > math.MaxInt64-chunk.Size {
			return errors.New("chunk sizes overflow")
		}
		sum += chunk.Size
	}
	if sum != f.Size {
		return fmt.Errorf("chunks total %d bytes, file size %d", sum, f.Size)
	}
	return nil
}

func validHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return false
		}
	}
	return true
}

// ValidPath reports whether p is a relative slash-separated path that does not
// escape the work tree.
func ValidPath(p string) bool {
	if p == "" || !utf8.ValidString(p) || strings.HasPrefix(p, "/") {
		return false
	}
	if strings.ContainsAny(p, "\\\x00") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

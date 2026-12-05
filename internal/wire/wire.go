// Package wire defines the JSON documents exchanged with a coordination
// server. A bundle carries a commit with everything needed to record it.
package wire

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/meta"
	"github.com/abrooka/tome/internal/worktree"
)

// Bundle is a commit, its manifest and the file indexes of chunked files.
// Whole-file entries carry their bytes in one object and need no index.
type Bundle struct {
	Commit   meta.Commit      `json:"commit"`
	Manifest meta.Manifest    `json:"manifest"`
	Files    []meta.FileIndex `json:"files"`
}

// Metadata is a validated bundle converted to the records the database stores.
type Metadata struct {
	CommitHash   string
	ParentHash   string
	ManifestHash string
	AuthorName   string
	AuthorEmail  string
	Message      string
	CreatedAtNS  int64

	Entries []db.ManifestEntry
	Files   []db.FileRecord
}

func (b Bundle) Encode() ([]byte, error) {
	return json.Marshal(b)
}

func Decode(data []byte) (Bundle, error) {
	var b Bundle
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return Bundle{}, err
	}
	if dec.More() {
		return Bundle{}, errors.New("trailing data after bundle")
	}
	return b, nil
}

// Metadata validates the bundle's hashes and referential integrity and
// converts it into database records. The declared commit hash is checked by
// the caller, since the bundle document itself does not name it.
func (b Bundle) Metadata() (Metadata, error) {
	_, commitHash, err := b.Commit.Encode()
	if err != nil {
		return Metadata{}, fmt.Errorf("commit: %w", err)
	}
	_, manifestHash, err := b.Manifest.Encode()
	if err != nil {
		return Metadata{}, fmt.Errorf("manifest: %w", err)
	}
	if manifestHash != b.Commit.Manifest {
		return Metadata{}, fmt.Errorf("manifest hash %s, commit names %s", manifestHash, b.Commit.Manifest)
	}

	indexes := make(map[string]meta.FileIndex, len(b.Files))
	for _, idx := range b.Files {
		if _, _, err := idx.Encode(); err != nil {
			return Metadata{}, fmt.Errorf("file index: %w", err)
		}
		if _, dup := indexes[idx.File]; dup {
			return Metadata{}, fmt.Errorf("duplicate file index %s", idx.File)
		}
		indexes[idx.File] = idx
	}

	m := Metadata{
		CommitHash:   commitHash,
		ParentHash:   b.Commit.Parent,
		ManifestHash: manifestHash,
		AuthorName:   b.Commit.Author.Name,
		AuthorEmail:  b.Commit.Author.Email,
		Message:      b.Commit.Message,
		CreatedAtNS:  b.Commit.CreatedAt.UnixNano(),
		Entries:      make([]db.ManifestEntry, 0, len(b.Manifest.Entries)),
	}

	referenced := make(map[string]bool, len(indexes))
	wholeSizes := make(map[string]int64)
	for _, e := range b.Manifest.Entries {
		var mtimeNS int64
		if e.MTime != nil {
			mtimeNS = e.MTime.UnixNano()
		}
		m.Entries = append(m.Entries, db.ManifestEntry{
			Path:     e.Path,
			PathFold: worktree.FoldPath(e.Path),
			FileHash: e.File,
			Size:     e.Size,
			MTimeNS:  mtimeNS,
			Mode:     e.Mode,
		})

		idx, ok := indexes[e.File]
		if ok {
			if idx.Size != e.Size {
				return Metadata{}, fmt.Errorf("file %s: index size %d, manifest size %d", e.File, idx.Size, e.Size)
			}
			referenced[e.File] = true
			continue
		}
		if size, dup := wholeSizes[e.File]; dup {
			if size != e.Size {
				return Metadata{}, fmt.Errorf("file %s: conflicting sizes %d and %d", e.File, size, e.Size)
			}
			continue
		}
		wholeSizes[e.File] = e.Size
		m.Files = append(m.Files, db.FileRecord{Hash: e.File, Size: e.Size, Layout: "whole"})
	}

	for hash, idx := range indexes {
		if !referenced[hash] {
			return Metadata{}, fmt.Errorf("file index %s is not in the manifest", hash)
		}
		m.Files = append(m.Files, fileRecord(idx))
	}
	return m, nil
}

func fileRecord(idx meta.FileIndex) db.FileRecord {
	record := db.FileRecord{
		Hash:      idx.File,
		Size:      idx.Size,
		Layout:    "chunked",
		Chunker:   idx.Chunker,
		ChunkSize: idx.ChunkSize,
		Chunks:    make([]db.ChunkRecord, len(idx.Chunks)),
	}
	for i, c := range idx.Chunks {
		record.Chunks[i] = db.ChunkRecord{Seq: i, Hash: c.Hash, Size: c.Size}
	}
	return record
}

func timeUnix(ns int64) time.Time {
	return time.Unix(0, ns).UTC()
}

// FromCommit rebuilds the bundle a client uploaded for commitHash, reading the
// metadata database.
func FromCommit(ctx context.Context, d *sql.DB, commitHash string) (Bundle, error) {
	commit, err := db.GetCommit(ctx, d, commitHash)
	if err != nil {
		return Bundle{}, err
	}
	entries, err := db.ListManifestEntries(ctx, d, commit.ManifestHash)
	if err != nil {
		return Bundle{}, err
	}

	b := Bundle{
		Commit: meta.Commit{
			Author:    meta.Author{Email: commit.AuthorEmail, Name: commit.AuthorName},
			CreatedAt: timeUnix(commit.CreatedAtNS),
			Manifest:  commit.ManifestHash,
			Message:   commit.Message,
			Parent:    commit.ParentHash,
			Schema:    meta.SchemaVersion,
		},
		Manifest: meta.Manifest{Schema: meta.SchemaVersion},
	}

	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		entry := meta.Entry{File: e.FileHash, Mode: e.Mode, Path: e.Path, Size: e.Size}
		if e.MTimeNS != 0 {
			t := timeUnix(e.MTimeNS)
			entry.MTime = &t
		}
		b.Manifest.Entries = append(b.Manifest.Entries, entry)

		if seen[e.FileHash] {
			continue
		}
		seen[e.FileHash] = true
		record, err := db.GetFile(ctx, d, e.FileHash)
		if err != nil {
			return Bundle{}, fmt.Errorf("file %s: %w", e.FileHash, err)
		}
		if record.Layout != "chunked" {
			continue
		}
		idx := meta.FileIndex{
			ChunkSize: record.ChunkSize,
			Chunker:   record.Chunker,
			File:      record.Hash,
			Schema:    meta.SchemaVersion,
			Size:      record.Size,
		}
		for _, c := range record.Chunks {
			idx.Chunks = append(idx.Chunks, meta.Chunk{Hash: c.Hash, Size: c.Size})
		}
		b.Files = append(b.Files, idx)
	}
	return b, nil
}

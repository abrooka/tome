package repo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/abrooka/tome/internal/chunker"
	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	tomehash "github.com/abrooka/tome/internal/hash"
	"github.com/abrooka/tome/internal/meta"
	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/worktree"
)

var (
	ErrNothingToCommit = errors.New("nothing to commit")
	ErrEmptyMessage    = errors.New("commit message is required")
)

type CommitOptions struct {
	Deep bool
}

// Commit uploads missing objects and records a snapshot of the work tree.
func (r *Repo) Commit(ctx context.Context, message string, opts CommitOptions) (string, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return "", ErrEmptyMessage
	}
	if strings.TrimSpace(r.Config.Author.Name) == "" {
		return "", errors.New("author name is not configured")
	}
	if _, err := db.LatestOpenCheckout(ctx, r.meta); err == nil {
		return "", errors.New("a checkout is incomplete; run tome switch or tome pull to resume it")
	} else if !errors.Is(err, db.ErrNotFound) {
		return "", err
	}

	entries, err := r.snapshot(ctx, opts.Deep)
	if err != nil {
		return "", err
	}
	head, err := r.headEntries(ctx)
	if err != nil {
		return "", err
	}
	if !hasChanges(entries, head) {
		return "", ErrNothingToCommit
	}

	parent := ""
	ref, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	switch {
	case err == nil:
		parent = ref.CommitHash
	case !errors.Is(err, db.ErrNotFound):
		return "", err
	}

	files := make([]db.FileRecord, 0, len(entries))
	manifestEntries := make([]db.ManifestEntry, 0, len(entries))
	for _, e := range entries {
		record, err := r.storeFile(ctx, e)
		if err != nil {
			return "", fmt.Errorf("%s: %w", e.Path, err)
		}
		files = append(files, record)
		manifestEntries = append(manifestEntries, db.ManifestEntry{
			Path:     e.Path,
			PathFold: worktree.FoldPath(e.Path),
			FileHash: e.File,
			Size:     e.Size,
			MTimeNS:  timeNS(e.MTime),
			Mode:     e.Mode,
		})
	}

	manifest := meta.Manifest{Entries: entries, Schema: meta.SchemaVersion}
	_, manifestHash, err := manifest.Encode()
	if err != nil {
		return "", err
	}

	now := time.Now().UTC()
	commit := meta.Commit{
		Author:    meta.Author{Name: r.Config.Author.Name, Email: r.Config.Author.Email},
		CreatedAt: now,
		Manifest:  manifestHash,
		Message:   message,
		Parent:    parent,
		Schema:    meta.SchemaVersion,
	}
	_, commitHash, err := commit.Encode()
	if err != nil {
		return "", err
	}

	if err := db.WriteCommit(ctx, r.repoDB, db.CommitWrite{
		Hash:         commitHash,
		ParentHash:   parent,
		ManifestHash: manifestHash,
		AuthorName:   commit.Author.Name,
		AuthorEmail:  commit.Author.Email,
		Message:      message,
		CreatedAtNS:  now.UnixNano(),
		Entries:      manifestEntries,
		Files:        files,
		RefName:      r.Config.Branch,
		UpdatedBy:    commit.Author.Name,
		UpdatedAtNS:  now.UnixNano(),
	}); err != nil {
		return "", err
	}
	if err := r.recordCheckout(ctx, commitHash); err != nil {
		return "", err
	}

	return commitHash, nil
}

func hasChanges(entries []meta.Entry, head map[string]db.ManifestEntry) bool {
	if len(entries) != len(head) {
		return true
	}
	for _, e := range entries {
		h, ok := head[e.Path]
		if !ok || h.FileHash != e.File || h.Mode != e.Mode {
			return true
		}
	}
	return false
}

func (r *Repo) storeFile(ctx context.Context, e meta.Entry) (db.FileRecord, error) {
	path := filepath.Join(r.Worktree, filepath.FromSlash(e.Path))
	if e.Size <= r.Config.Chunk.Threshold {
		if err := r.ensureFileObject(ctx, e.File, path, e.Size); err != nil {
			return db.FileRecord{}, err
		}
		return db.FileRecord{Hash: e.File, Size: e.Size, Layout: "whole"}, nil
	}
	return r.storeChunkedFile(ctx, e, path)
}

func (r *Repo) storeChunkedFile(ctx context.Context, e meta.Entry, path string) (db.FileRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return db.FileRecord{}, err
	}
	defer func() { _ = f.Close() }()

	algorithm := r.Config.Chunk.Chunker
	if algorithm == "" {
		algorithm = chunker.Fixed
	}
	chunkSize := r.Config.Chunk.Size
	total := sha256.New()
	var records []db.ChunkRecord
	var indexChunks []meta.Chunk

	err = chunker.Iterate(f, algorithm, chunkSize, func(data []byte) error {
		total.Write(data)
		sum := tomehash.Bytes(data)
		if err := r.ensureObject(ctx, objectKey(sum), bytes.NewReader(data), int64(len(data))); err != nil {
			return err
		}
		seq := len(records)
		records = append(records, db.ChunkRecord{Seq: seq, Hash: sum, Size: int64(len(data))})
		indexChunks = append(indexChunks, meta.Chunk{Hash: sum, Size: int64(len(data))})
		return nil
	})
	if err != nil {
		return db.FileRecord{}, err
	}

	if got := hex.EncodeToString(total.Sum(nil)); got != e.File {
		return db.FileRecord{}, fmt.Errorf("content changed during commit: hash %s, want %s", got, e.File)
	}

	index := meta.FileIndex{
		ChunkSize: chunkSize,
		Chunker:   algorithm,
		Chunks:    indexChunks,
		File:      e.File,
		Schema:    meta.SchemaVersion,
		Size:      e.Size,
	}
	if _, _, err := index.Encode(); err != nil {
		return db.FileRecord{}, err
	}

	return db.FileRecord{
		Hash:      e.File,
		Size:      e.Size,
		Layout:    "chunked",
		Chunker:   algorithm,
		ChunkSize: chunkSize,
		Chunks:    records,
	}, nil
}

func (r *Repo) ensureFileObject(ctx context.Context, sum, path string, size int64) error {
	store := r.objectStore()
	key := objectKey(sum)
	info, err := store.Stat(ctx, key)
	if err == nil {
		if info.Size != size {
			return fmt.Errorf("object %s has size %d, want %d", key, info.Size, size)
		}
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	return store.Put(ctx, key, &verifyReader{r: f, h: sha256.New(), want: sum}, size)
}

func (r *Repo) ensureObject(ctx context.Context, key string, body io.Reader, size int64) error {
	store := r.objectStore()
	info, err := store.Stat(ctx, key)
	if err == nil {
		if info.Size != size {
			return fmt.Errorf("object %s has size %d, want %d", key, info.Size, size)
		}
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return store.Put(ctx, key, body, size)
}

// objectStore is where commits write objects: the local cache in server mode so
// a commit does not depend on the server, and the remote itself in local mode.
func (r *Repo) objectStore() storage.Store {
	if r.Config.Mode == config.ModeServer {
		return r.cache
	}
	return r.store
}

func objectKey(sum string) string {
	return "objects/" + sum[:2] + "/" + sum
}

type verifyReader struct {
	r    io.Reader
	h    hash.Hash
	want string
}

func (v *verifyReader) Read(p []byte) (int, error) {
	n, err := v.r.Read(p)
	if n > 0 {
		_, _ = v.h.Write(p[:n])
	}
	if errors.Is(err, io.EOF) {
		if got := hex.EncodeToString(v.h.Sum(nil)); got != v.want {
			return n, fmt.Errorf("content changed during upload: hash %s, want %s", got, v.want)
		}
	}
	return n, err
}

func timeNS(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return t.UnixNano()
}

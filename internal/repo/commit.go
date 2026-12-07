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
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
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
	// Paths limits the commit to the given work tree paths. Every other tracked
	// path keeps its HEAD version, so a partial commit records the selected
	// changes on top of the previous snapshot. Empty selects the whole work tree.
	Paths []string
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

	manifestEntriesSource := entries
	storeEntries := entries
	if len(opts.Paths) > 0 {
		manifestEntriesSource, storeEntries, err = selectEntries(entries, head, opts.Paths)
		if err != nil {
			return "", err
		}
	}
	if !hasChanges(manifestEntriesSource, head) {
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

	files := make([]db.FileRecord, 0, len(storeEntries))
	progress := newCommitTracker(r.CommitProgress, len(storeEntries))
	for _, e := range storeEntries {
		record, err := r.storeFile(ctx, e)
		if err != nil {
			return "", fmt.Errorf("%s: %w", e.Path, err)
		}
		files = append(files, record)
		progress.done(e.Path, e.Size)
	}

	manifestEntries := make([]db.ManifestEntry, 0, len(manifestEntriesSource))
	for _, e := range manifestEntriesSource {
		manifestEntries = append(manifestEntries, db.ManifestEntry{
			Path:     e.Path,
			PathFold: worktree.FoldPath(e.Path),
			FileHash: e.File,
			Size:     e.Size,
			MTimeNS:  timeNS(e.MTime),
			Mode:     e.Mode,
		})
	}

	manifest := meta.Manifest{Entries: manifestEntriesSource, Schema: meta.SchemaVersion}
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

// selectEntries builds the manifest for a partial commit. Selected paths take
// their current work tree state and every other tracked path keeps its HEAD
// entry. A selected tracked path missing from the work tree becomes a deletion;
// a selected path that was never tracked is ignored, because a stale selection
// (a new file added to the list and then deleted) has nothing to commit.
//
// It also returns the entries whose objects must be uploaded: selected paths
// that differ from HEAD. HEAD entries already have their objects stored.
func selectEntries(snapshot []meta.Entry, head map[string]db.ManifestEntry, selected []string) ([]meta.Entry, []meta.Entry, error) {
	chosen := make(map[string]bool, len(selected))
	for _, p := range selected {
		if !meta.ValidPath(p) {
			return nil, nil, fmt.Errorf("invalid path %q", p)
		}
		chosen[p] = true
	}

	byPath := make(map[string]meta.Entry, len(snapshot))
	for _, e := range snapshot {
		byPath[e.Path] = e
	}

	merged := make([]meta.Entry, 0, len(snapshot))
	stored := make([]meta.Entry, 0, len(chosen))
	for _, e := range snapshot {
		if !chosen[e.Path] {
			if h, ok := head[e.Path]; ok {
				merged = append(merged, entryFromManifest(h))
			}
			continue
		}
		merged = append(merged, e)
		if h, ok := head[e.Path]; !ok || h.FileHash != e.File || h.Mode != e.Mode {
			stored = append(stored, e)
		}
	}

	for p, h := range head {
		if _, ok := byPath[p]; ok || chosen[p] {
			continue
		}
		merged = append(merged, entryFromManifest(h))
	}

	sort.Slice(merged, func(i, j int) bool { return merged[i].Path < merged[j].Path })
	sort.Slice(stored, func(i, j int) bool { return stored[i].Path < stored[j].Path })
	return merged, stored, nil
}

func entryFromManifest(e db.ManifestEntry) meta.Entry {
	return meta.Entry{
		File:  e.FileHash,
		Mode:  e.Mode,
		MTime: mtime(e.MTimeNS),
		Path:  e.Path,
		Size:  e.Size,
	}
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

	uploads := newObjectUploader(ctx, r.objectStore(), objectUploadWorkers)
	iterErr := chunker.Iterate(f, algorithm, chunkSize, func(data []byte) error {
		total.Write(data)
		sum := tomehash.Bytes(data)
		if err := uploads.submit(objectKey(sum), sum, append([]byte(nil), data...)); err != nil {
			return err
		}
		seq := len(records)
		records = append(records, db.ChunkRecord{Seq: seq, Hash: sum, Size: int64(len(data))})
		indexChunks = append(indexChunks, meta.Chunk{Hash: sum, Size: int64(len(data))})
		return nil
	})
	if uploadErr := uploads.wait(); uploadErr != nil {
		return db.FileRecord{}, uploadErr
	}
	if iterErr != nil {
		return db.FileRecord{}, iterErr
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
	return putObject(ctx, r.objectStore(), key, path.Base(key), body, size)
}

// putObject stores body under key unless an object of the same size is already
// there, verifying the content hash while writing.
func putObject(ctx context.Context, store storage.Store, key, sum string, body io.Reader, size int64) error {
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
	return store.Put(ctx, key, &verifyReader{r: body, h: sha256.New(), want: sum}, size)
}

// objectUploadWorkers bounds concurrent chunk uploads; each worker may hold one
// chunk-sized buffer.
const objectUploadWorkers = 4

type objectUpload struct {
	key  string
	sum  string
	data []byte
}

// objectUploader uploads chunks with a bounded worker pool while the chunker
// keeps streaming the file.
type objectUploader struct {
	ctx   context.Context
	store storage.Store
	jobs  chan objectUpload
	wg    sync.WaitGroup

	mu  sync.Mutex
	err error
}

func newObjectUploader(ctx context.Context, store storage.Store, workers int) *objectUploader {
	u := &objectUploader{
		ctx:   ctx,
		store: store,
		jobs:  make(chan objectUpload, workers),
	}
	u.wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer u.wg.Done()
			for job := range u.jobs {
				if u.firstErr() != nil {
					continue
				}
				if err := putObject(u.ctx, u.store, job.key, job.sum, bytes.NewReader(job.data), int64(len(job.data))); err != nil {
					u.setErr(err)
				}
			}
		}()
	}
	return u
}

func (u *objectUploader) submit(key, sum string, data []byte) error {
	if err := u.firstErr(); err != nil {
		return err
	}
	select {
	case u.jobs <- objectUpload{key: key, sum: sum, data: data}:
		return nil
	case <-u.ctx.Done():
		return u.ctx.Err()
	}
}

func (u *objectUploader) wait() error {
	close(u.jobs)
	u.wg.Wait()
	return u.firstErr()
}

func (u *objectUploader) firstErr() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.err
}

func (u *objectUploader) setErr(err error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.err == nil {
		u.err = err
	}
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

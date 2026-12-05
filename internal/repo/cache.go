package repo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/abrooka/tome/internal/chunker"
	"github.com/abrooka/tome/internal/config"
)

// cachePath returns the local object cache path for sum, or "" for an invalid
// hash. The cache mirrors the remote layout under .tome/objects.
func (r *Repo) cachePath(sum string) string {
	if len(sum) != 64 {
		return ""
	}
	return filepath.Join(r.Worktree, ".tome", "objects", sum[:2], sum)
}

// openObject returns an object reader, preferring the local cache and filling
// the cache while reading from remote storage. Cache writes are best effort:
// content is re-verified by the caller (whole-file hash or chunk hash), so a
// damaged cache entry fails loudly instead of being trusted.
func (r *Repo) openObject(ctx context.Context, sum string) (io.ReadCloser, error) {
	if path := r.cachePath(sum); path != "" {
		f, err := os.Open(path)
		if err == nil {
			return f, nil
		}
		// The cache is best effort: fall back to the remote when an entry
		// cannot be opened. Concurrent cache fills can briefly collide with a
		// reader on Windows, and a damaged entry is still verified by callers.
	}

	rc, err := r.store.Get(ctx, objectKey(sum))
	if err != nil {
		return nil, err
	}

	path := r.cachePath(sum)
	if path == "" {
		return rc, nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return rc, nil
	}
	tmp, err := os.CreateTemp(dir, ".incoming-*")
	if err != nil {
		return rc, nil
	}
	return &cachedObject{src: rc, tmp: tmp, tmpName: tmp.Name(), dst: path}, nil
}

// cachedObject tees remote reads into a temp file and promotes it to the cache
// on EOF. Any cache failure is ignored: the read itself must keep working.
type cachedObject struct {
	src     io.ReadCloser
	tmp     *os.File
	tmpName string
	dst     string
	done    bool
}

func (c *cachedObject) Read(p []byte) (int, error) {
	n, err := c.src.Read(p)
	if n > 0 && c.tmp != nil {
		if _, werr := c.tmp.Write(p[:n]); werr != nil {
			c.discard()
		}
	}
	if errors.Is(err, io.EOF) {
		c.finish()
	}
	return n, err
}

func (c *cachedObject) Close() error {
	if !c.done {
		c.discard()
	}
	return c.src.Close()
}

func (c *cachedObject) finish() {
	c.done = true
	if c.tmp == nil {
		return
	}
	if err := c.tmp.Sync(); err != nil {
		c.discard()
		return
	}
	if err := c.tmp.Close(); err != nil {
		c.discard()
		return
	}
	c.tmp = nil
	if err := os.Rename(c.tmpName, c.dst); err != nil {
		_ = os.Remove(c.tmpName)
	}
}

func (c *cachedObject) discard() {
	if c.tmp != nil {
		_ = c.tmp.Close()
		c.tmp = nil
	}
	_ = os.Remove(c.tmpName)
}

func (r *Repo) evictFromCache(sum string) {
	if path := r.cachePath(sum); path != "" {
		_ = os.Remove(path)
	}
}

// chunkPrefetchWorkers bounds concurrent chunk downloads, each holding at most
// one chunk-sized buffer or temp file.
const chunkPrefetchWorkers = 4

// prefetchChunks fills the cache with the given chunks in parallel so the
// sequential assembly that follows reads them from disk. Only server mode
// benefits; local mode reads the remote folder directly.
func (r *Repo) prefetchChunks(ctx context.Context, chunks []chunker.Chunk) error {
	if r.Config.Mode != config.ModeServer || len(chunks) < 2 {
		return nil
	}

	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		wg       sync.WaitGroup
		once     sync.Once
		firstErr error
	)
	fail := func(err error) {
		once.Do(func() {
			firstErr = err
			cancel()
		})
	}

	workers := chunkPrefetchWorkers
	if len(chunks) < workers {
		workers = len(chunks)
	}
	jobs := make(chan chunker.Chunk)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for chunk := range jobs {
				if err := r.prefetchChunk(workerCtx, chunk); err != nil {
					fail(err)
					return
				}
			}
		}()
	}

feed:
	for _, chunk := range chunks {
		select {
		case jobs <- chunk:
		case <-workerCtx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()

	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

func (r *Repo) prefetchChunk(ctx context.Context, chunk chunker.Chunk) error {
	rc, err := r.openObject(ctx, chunk.Hash)
	if err != nil {
		return fmt.Errorf("chunk %s: %w", chunk.Hash, err)
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(rc, chunk.Size+1))
	closeErr := rc.Close()
	if readErr != nil {
		return fmt.Errorf("chunk %s: %w", chunk.Hash, readErr)
	}
	if closeErr != nil {
		return fmt.Errorf("chunk %s: %w", chunk.Hash, closeErr)
	}
	return nil
}

// pruneObjectCache removes cached objects not referenced by keep (keyed by the
// remote object key) and returns how many it removed, or would remove.
func (r *Repo) pruneObjectCache(keep map[string]bool, dryRun bool) (int, error) {
	root := filepath.Join(r.Worktree, ".tome", "objects")
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}

	removed := 0
	for _, dir := range entries {
		if !dir.IsDir() {
			continue
		}
		dirPath := filepath.Join(root, dir.Name())
		files, err := os.ReadDir(dirPath)
		if err != nil {
			return removed, err
		}
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			key := "objects/" + dir.Name() + "/" + f.Name()
			if keep[key] {
				continue
			}
			removed++
			if dryRun {
				continue
			}
			if err := os.Remove(filepath.Join(dirPath, f.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return removed, err
			}
		}
		if !dryRun {
			_ = os.Remove(dirPath)
		}
	}
	return removed, nil
}

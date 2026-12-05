package repo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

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

// CacheTrim reports how a local object cache trim went. Sizes are bytes.
type CacheTrim struct {
	DryRun         bool
	Removed        int
	RemovedBytes   int64
	Remaining      int
	RemainingBytes int64
}

type cacheFile struct {
	path string
	key  string
	size int64
	mod  time.Time
}

// cacheFiles lists the objects in the local cache, ignoring temp files of
// cache fills in progress.
func (r *Repo) cacheFiles() ([]cacheFile, error) {
	root := filepath.Join(r.Worktree, ".tome", "objects")
	dirs, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var files []cacheFile
	for _, dir := range dirs {
		if !dir.IsDir() || len(dir.Name()) != 2 {
			continue
		}
		dirPath := filepath.Join(root, dir.Name())
		entries, err := os.ReadDir(dirPath)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || len(name) != 64 {
				continue
			}
			info, err := e.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			files = append(files, cacheFile{
				path: filepath.Join(dirPath, name),
				key:  "objects/" + dir.Name() + "/" + name,
				size: info.Size(),
				mod:  info.ModTime(),
			})
		}
	}
	return files, nil
}

// trimObjectCache removes cached objects that keep (keyed by remote object
// key) does not protect, oldest first, until the cache is at most maxBytes.
// A zero maxBytes removes every unprotected entry. Entries keep protects are
// never removed; if they alone exceed maxBytes the result reports the
// remaining size as it is.
func (r *Repo) trimObjectCache(keep map[string]bool, maxBytes int64, dryRun bool, progress GCProgressFunc) (CacheTrim, error) {
	files, err := r.cacheFiles()
	if err != nil {
		return CacheTrim{DryRun: dryRun}, err
	}

	var evict []cacheFile
	trim := CacheTrim{DryRun: dryRun, Remaining: len(files)}
	for _, f := range files {
		trim.RemainingBytes += f.size
		if !keep[f.key] {
			evict = append(evict, f)
		}
	}
	sort.Slice(evict, func(i, j int) bool {
		if !evict[i].mod.Equal(evict[j].mod) {
			return evict[i].mod.Before(evict[j].mod)
		}
		return evict[i].key < evict[j].key
	})

	tracker := newCacheTracker(progress, len(evict))
	for _, f := range evict {
		if maxBytes > 0 && trim.RemainingBytes <= maxBytes {
			break
		}
		if !dryRun {
			if err := os.Remove(f.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return trim, fmt.Errorf("remove cached object %s: %w", f.key, err)
			}
			tracker.evicted(f.size)
		}
		trim.Removed++
		trim.RemovedBytes += f.size
		trim.RemainingBytes -= f.size
		trim.Remaining--
	}

	if !dryRun {
		if err := r.removeEmptyCacheDirs(); err != nil {
			return trim, err
		}
	}
	return trim, nil
}

func (r *Repo) removeEmptyCacheDirs() error {
	root := filepath.Join(r.Worktree, ".tome", "objects")
	dirs, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if dir.IsDir() {
			_ = os.Remove(filepath.Join(root, dir.Name()))
		}
	}
	return nil
}

// TrimCache bounds the local object cache by evicting entries no local ref
// reaches, oldest first. Objects a local branch needs are never removed, so
// unpushed commits keep the content their push will upload. It works in both
// modes; a zero maxBytes evicts every unreferenced entry. Evictions report
// through GCProgress when it is set.
func (r *Repo) TrimCache(ctx context.Context, maxBytes int64, dryRun bool) (CacheTrim, error) {
	reachable, err := r.reachableSets(ctx)
	if err != nil {
		return CacheTrim{DryRun: dryRun}, err
	}
	return r.trimObjectCache(reachable.objects, maxBytes, dryRun, r.GCProgress)
}

package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/storage/folder"
)

var (
	errInvalidRepo  = errors.New("invalid repository name")
	errRepoNotFound = errors.New("repository not found")
)

type repos struct {
	root string

	// newStore overrides the default folder store, for example to place
	// objects in object storage while metadata stays on disk.
	newStore func(repoID, dir string) (storage.Store, error)

	mu   sync.Mutex
	open map[string]*repoHandle
}

type repoHandle struct {
	id    string
	dir   string
	db    *sql.DB
	store storage.Store

	quotaMu     sync.Mutex
	quotaLoaded bool
	objectCount int64
	objectBytes int64
}

// deletingMarker is written before a repository is cleaned up. A directory
// carrying it is treated as absent, so a deletion becomes visible at once even
// while in-flight readers still hold files open.
const deletingMarker = "deleting"

func newRepos(root string) *repos {
	rs := &repos{root: root, open: make(map[string]*repoHandle)}
	rs.removeDeleted()
	return rs
}

// removeDeleted clears repositories whose deletion was interrupted.
func (rs *repos) removeDeleted() {
	entries, err := os.ReadDir(rs.root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !validRepoID(entry.Name()) {
			continue
		}
		dir := filepath.Join(rs.root, entry.Name())
		if _, err := os.Stat(filepath.Join(dir, "_meta", deletingMarker)); err == nil {
			_ = os.RemoveAll(dir)
		}
	}
}

// get opens a repository, creating its directory and database on first use.
func (rs *repos) get(ctx context.Context, id string) (*repoHandle, error) {
	if !validRepoID(id) {
		return nil, errInvalidRepo
	}

	rs.mu.Lock()
	defer rs.mu.Unlock()
	if h, ok := rs.open[id]; ok {
		return h, nil
	}

	dir := filepath.Join(rs.root, id)
	if _, err := os.Stat(filepath.Join(dir, "_meta", deletingMarker)); err == nil {
		// A push recreates the repository after deletion: drop the remains and
		// start over.
		_ = os.RemoveAll(dir)
	}
	if err := os.MkdirAll(filepath.Join(dir, "_meta"), 0o755); err != nil {
		return nil, err
	}
	return rs.openLocked(ctx, id, dir)
}

// openExisting returns an existing repository without creating one. A repository with
// no metadata yields errRepoNotFound.
func (rs *repos) openExisting(ctx context.Context, id string) (*repoHandle, error) {
	if !validRepoID(id) {
		return nil, errInvalidRepo
	}

	rs.mu.Lock()
	defer rs.mu.Unlock()
	if h, ok := rs.open[id]; ok {
		return h, nil
	}

	dir := filepath.Join(rs.root, id)
	if repoMissing(dir) {
		return nil, errRepoNotFound
	}
	return rs.openLocked(ctx, id, dir)
}

// repoMissing reports whether dir has no repository metadata or is marked for
// deletion.
func repoMissing(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "_meta", deletingMarker)); err == nil {
		return true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "_meta", "repo.db")); err != nil {
		return true
	}
	return false
}

func (rs *repos) openLocked(ctx context.Context, id, dir string) (*repoHandle, error) {
	d, err := db.Open(filepath.Join(dir, "_meta", "repo.db"))
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx, d); err != nil {
		_ = d.Close()
		return nil, err
	}
	store, err := rs.newStoreFor(id, dir)
	if err != nil {
		_ = d.Close()
		return nil, err
	}

	h := &repoHandle{id: id, dir: dir, db: d, store: store}
	rs.open[id] = h
	return h, nil
}

func (rs *repos) newStoreFor(id, dir string) (storage.Store, error) {
	if rs.newStore != nil {
		return rs.newStore(id, dir)
	}
	return folder.New(dir)
}

func (rs *repos) close() error {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	var errs []error
	for id, h := range rs.open {
		errs = append(errs, h.db.Close())
		delete(rs.open, id)
	}
	return errors.Join(errs...)
}

// list returns the repositories that have metadata on disk, sorted by name.
func (rs *repos) list() ([]string, error) {
	entries, err := os.ReadDir(rs.root)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || !validRepoID(id) {
			continue
		}
		if repoMissing(filepath.Join(rs.root, id)) {
			continue
		}
		names = append(names, id)
	}
	sort.Strings(names)
	return names, nil
}

// remove deletes a repository. It writes a marker that hides the repository
// from reads and listings immediately, closes its handle so no new work starts,
// then deletes objects through the store and the directory tree. Requests
// already streaming objects can finish on the files; anything left behind
// because files are still open is removed when the server next starts. It
// reports whether the repository was present.
func (rs *repos) remove(ctx context.Context, id string) (bool, error) {
	dir := filepath.Join(rs.root, id)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if _, err := os.Stat(filepath.Join(dir, "_meta", deletingMarker)); err == nil {
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}

	if err := os.MkdirAll(filepath.Join(dir, "_meta"), 0o755); err != nil {
		return true, err
	}
	if err := os.WriteFile(filepath.Join(dir, "_meta", deletingMarker), nil, 0o644); err != nil {
		return true, err
	}

	rs.mu.Lock()
	h := rs.open[id]
	delete(rs.open, id)
	rs.mu.Unlock()
	if h != nil {
		_ = h.db.Close()
	}

	if store, err := rs.newStoreFor(id, dir); err == nil {
		if objects, err := store.List(ctx, "objects/"); err == nil {
			for _, obj := range objects {
				_ = store.Delete(ctx, obj.Key)
			}
		}
	}
	_ = os.RemoveAll(dir)
	return true, nil
}

func validRepoID(id string) bool {
	if id == "" || len(id) > 64 || strings.HasPrefix(id, ".") {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

func (h *repoHandle) objectKey(hash string) string {
	return fmt.Sprintf("objects/%s/%s", hash[:2], hash)
}

// metadataBytes returns the size of the files in the repository's _meta
// directory, including the SQLite database and its WAL.
func (h *repoHandle) metadataBytes() (int64, error) {
	entries, err := os.ReadDir(filepath.Join(h.dir, "_meta"))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var total int64
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return 0, err
		}
		total += info.Size()
	}
	return total, nil
}

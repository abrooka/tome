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

func newRepos(root string) *repos {
	return &repos{root: root, open: make(map[string]*repoHandle)}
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
	if _, err := os.Stat(filepath.Join(dir, "_meta", "repo.db")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errRepoNotFound
		}
		return nil, err
	}
	return rs.openLocked(ctx, id, dir)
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
		if _, err := os.Stat(filepath.Join(rs.root, id, "_meta", "repo.db")); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		names = append(names, id)
	}
	sort.Strings(names)
	return names, nil
}

// remove deletes a repository's objects through its store and then its
// metadata directory. It reports whether the repository existed.
func (rs *repos) remove(ctx context.Context, id string) (bool, error) {
	dir := filepath.Join(rs.root, id)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}

	rs.mu.Lock()
	h := rs.open[id]
	delete(rs.open, id)
	rs.mu.Unlock()
	if h != nil {
		_ = h.db.Close()
	}

	store := storage.Store(nil)
	if h != nil {
		store = h.store
	} else {
		var err error
		store, err = rs.newStoreFor(id, dir)
		if err != nil {
			return true, err
		}
	}
	objects, err := store.List(ctx, "objects/")
	if err != nil {
		return true, err
	}
	for _, obj := range objects {
		if err := store.Delete(ctx, obj.Key); err != nil {
			return true, err
		}
	}
	return true, os.RemoveAll(dir)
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

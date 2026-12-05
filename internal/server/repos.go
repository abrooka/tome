package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/storage/folder"
)

var errInvalidRepo = errors.New("invalid repository name")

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

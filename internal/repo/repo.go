// Package repo opens a working copy and implements repository operations.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/storage/folder"
	"github.com/abrooka/tome/internal/storage/httpstore"
)

// BranchMain is the branch a new working copy starts on.
const BranchMain = config.DefaultBranch

// Repo is an open working copy.
type Repo struct {
	Worktree string
	Config   *config.Config

	// Progress receives checkout updates while switch, pull and restore write
	// files. It is ignored by previews and nil leaves reporting off.
	Progress ProgressFunc

	// UploadProgress receives object upload updates while push runs. Nil
	// leaves reporting off.
	UploadProgress UploadProgressFunc

	// FetchProgress receives commit download updates while fetch runs. Nil
	// leaves reporting off.
	FetchProgress FetchProgressFunc

	// VerifyProgress receives cached object rehash updates while a local verify
	// runs. Nil leaves reporting off.
	VerifyProgress VerifyProgressFunc

	// CommitProgress receives snapshot staging updates while commit runs. Nil
	// leaves reporting off.
	CommitProgress CommitProgressFunc

	// ScanProgress receives work tree hashing updates while a snapshot is
	// built. Nil leaves reporting off.
	ScanProgress ProgressFunc

	// MigrateProgress receives object copy updates while remote migration runs.
	// Nil leaves reporting off.
	MigrateProgress MigrateProgressFunc

	// GCProgress receives pruning updates while a local or server-mode gc
	// runs. Nil leaves reporting off and previews never report.
	GCProgress GCProgressFunc

	// RebaseProgress receives commit replay updates while a rebase runs. Nil
	// leaves reporting off and previews never report.
	RebaseProgress RebaseProgressFunc

	meta   *sql.DB
	repoDB *sql.DB
	store  storage.Store
	cache  storage.Store
}

// Open loads the working copy configuration and opens its databases.
func Open(worktree string) (*Repo, error) {
	abs, err := filepath.Abs(worktree)
	if err != nil {
		return nil, err
	}

	configPath := filepath.Join(abs, ".tome", "config.toml")
	cfg, err := config.Load(configPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s is not a TOME repository (run \"tome init\")", abs)
	}
	if err != nil {
		return nil, err
	}

	var metaDB, repoDB *sql.DB
	var store, cache storage.Store
	switch cfg.Mode {
	case config.ModeLocal:
		metaDB, err = openDB(filepath.Join(abs, ".tome", "meta.db"))
		if err != nil {
			return nil, err
		}
		repoDB, err = openDB(filepath.Join(cfg.Remote.Path, "_meta", "repo.db"))
		if err != nil {
			_ = metaDB.Close()
			return nil, err
		}
		store, err = folder.New(cfg.Remote.Path)
		if err != nil {
			_ = metaDB.Close()
			_ = repoDB.Close()
			return nil, err
		}
	case config.ModeServer:
		metaDB, err = openDB(filepath.Join(abs, ".tome", "meta.db"))
		if err != nil {
			return nil, err
		}
		repoDB, err = openDB(filepath.Join(abs, ".tome", "repo.db"))
		if err != nil {
			_ = metaDB.Close()
			return nil, err
		}
		// Objects are staged in the local cache (root .tome, so keys stay
		// objects/<aa>/<hash>); push uploads what the server is missing, so a
		// commit works while the server is unreachable.
		cache, err = folder.New(filepath.Join(abs, ".tome"))
		if err != nil {
			_ = metaDB.Close()
			_ = repoDB.Close()
			return nil, err
		}
		store = httpstore.New(cfg.Remote.Endpoint, cfg.Remote.Repo, cfg.Remote.Token)
	default:
		return nil, fmt.Errorf("mode %q is not implemented yet", cfg.Mode)
	}

	return &Repo{
		Worktree: abs,
		Config:   cfg,
		meta:     metaDB,
		repoDB:   repoDB,
		store:    store,
		cache:    cache,
	}, nil
}

func openDB(path string) (*sql.DB, error) {
	d, err := db.Open(path)
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(context.Background(), d); err != nil {
		_ = d.Close()
		return nil, err
	}
	return d, nil
}

// Close releases the databases.
func (r *Repo) Close() error {
	return errors.Join(r.meta.Close(), r.repoDB.Close())
}

// RemotePath returns the storage layer directory.
func (r *Repo) RemotePath() string {
	return r.Config.Remote.Path
}

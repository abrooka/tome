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
)

// BranchMain is the branch a new working copy starts on.
const BranchMain = config.DefaultBranch

// Repo is an open working copy in local mode.
type Repo struct {
	Worktree string
	Config   *config.Config

	meta   *sql.DB
	repoDB *sql.DB
	store  storage.Store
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
	if cfg.Mode != config.ModeLocal {
		return nil, fmt.Errorf("mode %q is not implemented yet", cfg.Mode)
	}

	metaDB, err := db.Open(filepath.Join(abs, ".tome", "meta.db"))
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(context.Background(), metaDB); err != nil {
		_ = metaDB.Close()
		return nil, err
	}

	repoDB, err := db.Open(filepath.Join(cfg.Remote.Path, "_meta", "repo.db"))
	if err != nil {
		_ = metaDB.Close()
		return nil, err
	}
	if err := db.Migrate(context.Background(), repoDB); err != nil {
		_ = metaDB.Close()
		_ = repoDB.Close()
		return nil, err
	}

	store, err := folder.New(cfg.Remote.Path)
	if err != nil {
		_ = metaDB.Close()
		_ = repoDB.Close()
		return nil, err
	}

	return &Repo{
		Worktree: abs,
		Config:   cfg,
		meta:     metaDB,
		repoDB:   repoDB,
		store:    store,
	}, nil
}

// Close releases the databases.
func (r *Repo) Close() error {
	return errors.Join(r.meta.Close(), r.repoDB.Close())
}

// RemotePath returns the storage layer directory.
func (r *Repo) RemotePath() string {
	return r.Config.Remote.Path
}

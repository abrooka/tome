package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
)

func TestRunInit(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	remote := filepath.Join(root, "remote")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runInit(context.Background(), &out, work, config.ModeLocal, remote); err != nil {
		t.Fatalf("init: %v", err)
	}

	cfg, err := config.Load(filepath.Join(work, ".tome", "config.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Mode != config.ModeLocal {
		t.Errorf("mode = %q", cfg.Mode)
	}
	if cfg.Remote.Path != remote {
		t.Errorf("remote path = %q, want %q", cfg.Remote.Path, remote)
	}

	repo, err := db.Open(filepath.Join(remote, "_meta", "repo.db"))
	if err != nil {
		t.Fatalf("open repo db: %v", err)
	}
	defer func() { _ = repo.Close() }()

	var repoID string
	var chunkSize int64
	if err := repo.QueryRow("SELECT repo_id, chunk_size FROM repo WHERE id = 1").
		Scan(&repoID, &chunkSize); err != nil {
		t.Fatalf("read repo: %v", err)
	}
	if repoID == "" {
		t.Error("repo_id is empty")
	}
	if chunkSize != config.DefaultChunkSize {
		t.Errorf("chunk_size = %d, want %d", chunkSize, config.DefaultChunkSize)
	}

	workDB, err := db.Open(filepath.Join(work, ".tome", "meta.db"))
	if err != nil {
		t.Fatalf("open work db: %v", err)
	}
	defer func() { _ = workDB.Close() }()

	var tables int
	if err := workDB.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'table'").Scan(&tables); err != nil {
		t.Fatalf("count tables: %v", err)
	}
	if tables == 0 {
		t.Error("working database has no tables")
	}

	if err := runInit(context.Background(), &out, work, config.ModeLocal, remote); err == nil {
		t.Error("expected second init to fail")
	}
}

func TestRunInitServerModeNotImplemented(t *testing.T) {
	if err := runInit(context.Background(), &bytes.Buffer{}, t.TempDir(), config.ModeServer, ""); err == nil {
		t.Error("expected server mode to be rejected")
	}
}

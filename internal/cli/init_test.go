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
	if err := runInit(context.Background(), &out, work, initOptions{mode: config.ModeLocal, remote: remote}); err != nil {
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

	if err := runInit(context.Background(), &out, work, initOptions{mode: config.ModeLocal, remote: remote}); err == nil {
		t.Error("expected second init to fail")
	}
}

func TestRunInitServerMode(t *testing.T) {
	work := t.TempDir()
	var out bytes.Buffer
	err := runInit(context.Background(), &out, work, initOptions{
		mode:     config.ModeServer,
		endpoint: "http://127.0.0.1:8080",
		repo:     "demo",
		token:    "secret",
	})
	if err != nil {
		t.Fatalf("init: %v", err)
	}

	cfg, err := config.Load(filepath.Join(work, ".tome", "config.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Mode != config.ModeServer || cfg.Remote.Type != config.RemoteHTTP {
		t.Errorf("mode = %q type = %q", cfg.Mode, cfg.Remote.Type)
	}
	if cfg.Remote.Endpoint != "http://127.0.0.1:8080" || cfg.Remote.Repo != "demo" || cfg.Remote.Token != "secret" {
		t.Errorf("remote = %+v", cfg.Remote)
	}
	if _, err := os.Stat(filepath.Join(work, ".tome", "repo.db")); err != nil {
		t.Errorf("local metadata cache: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, ".tome", "meta.db")); err != nil {
		t.Errorf("working database: %v", err)
	}
}

func TestRunInitFastCDC(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	remote := filepath.Join(root, "remote")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	opts := initOptions{mode: config.ModeLocal, remote: remote, chunker: "fastcdc"}
	if err := runInit(context.Background(), &out, work, opts); err != nil {
		t.Fatalf("init: %v", err)
	}

	cfg, err := config.Load(filepath.Join(work, ".tome", "config.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Chunk.Chunker != "fastcdc" {
		t.Errorf("chunker = %q, want fastcdc", cfg.Chunk.Chunker)
	}

	repo, err := db.Open(filepath.Join(remote, "_meta", "repo.db"))
	if err != nil {
		t.Fatalf("open repo db: %v", err)
	}
	defer func() { _ = repo.Close() }()

	var chunkerName string
	if err := repo.QueryRow("SELECT chunker FROM repo WHERE id = 1").Scan(&chunkerName); err != nil {
		t.Fatalf("read repo: %v", err)
	}
	if chunkerName != "fastcdc" {
		t.Errorf("repo chunker = %q, want fastcdc", chunkerName)
	}

	if err := runInit(context.Background(), &out, filepath.Join(root, "bad"), initOptions{
		mode: config.ModeLocal, remote: remote, chunker: "bogus",
	}); err == nil {
		t.Error("expected unknown chunker error")
	}
}

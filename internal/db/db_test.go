package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	d, err := Open(filepath.Join(t.TempDir(), "repo.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestMigrate(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()

	if err := Migrate(ctx, d); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := Migrate(ctx, d); err != nil {
		t.Fatalf("migrate again: %v", err)
	}

	var version int
	if err := d.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("read version: %v", err)
	}
	if version != SchemaVersion {
		t.Fatalf("version = %d, want %d", version, SchemaVersion)
	}

	tables := []string{
		"repo", "refs", "commits", "manifests", "manifest_entries",
		"files", "file_chunks", "work_index", "upstream_refs",
		"checkouts", "checkout_ops", "local_objects", "pending_uploads",
	}
	for _, name := range tables {
		var n int
		if err := d.QueryRowContext(ctx,
			"SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&n); err != nil {
			t.Fatalf("query table %s: %v", name, err)
		}
		if n != 1 {
			t.Errorf("table %s not found", name)
		}
	}
}

func TestInitRepo(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	opts := RepoOptions{
		RepoID:         "0123456789abcdef0123456789abcdef",
		Chunker:        "fixed",
		ChunkThreshold: 64 << 20,
		ChunkSize:      8 << 20,
		FormatVersion:  1,
		CreatedAtNS:    time.Now().UnixNano(),
	}
	if err := InitRepo(ctx, d, opts); err != nil {
		t.Fatalf("init repo: %v", err)
	}
	if err := InitRepo(ctx, d, opts); err != nil {
		t.Fatalf("init repo again: %v", err)
	}

	var repoID string
	var chunkSize int64
	if err := d.QueryRowContext(ctx, "SELECT repo_id, chunk_size FROM repo WHERE id = 1").
		Scan(&repoID, &chunkSize); err != nil {
		t.Fatalf("read repo: %v", err)
	}
	if repoID != opts.RepoID {
		t.Errorf("repo_id = %q, want %q", repoID, opts.RepoID)
	}
	if chunkSize != opts.ChunkSize {
		t.Errorf("chunk_size = %d, want %d", chunkSize, opts.ChunkSize)
	}
}

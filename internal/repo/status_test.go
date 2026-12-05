package repo

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/hash"
	"github.com/abrooka/tome/internal/meta"
	"github.com/abrooka/tome/internal/worktree"
)

func newTestRepo(t *testing.T) *Repo {
	t.Helper()

	root := t.TempDir()
	work := filepath.Join(root, "work")
	remote := filepath.Join(root, "remote")
	for _, dir := range []string{
		filepath.Join(work, ".tome"),
		filepath.Join(remote, "_meta"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cfg := config.Default(config.ModeLocal, remote)
	cfg.Author = config.Author{Name: "Tester", Email: "tester@example.com"}
	if err := config.Save(filepath.Join(work, ".tome", "config.toml"), cfg); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	repoDB, err := db.Open(filepath.Join(remote, "_meta", "repo.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, repoDB); err != nil {
		t.Fatal(err)
	}
	if err := db.InitRepo(ctx, repoDB, db.RepoOptions{
		RepoID:         "test",
		Chunker:        "fixed",
		ChunkThreshold: config.DefaultChunkThreshold,
		ChunkSize:      config.DefaultChunkSize,
		FormatVersion:  1,
		CreatedAtNS:    time.Now().UnixNano(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repoDB.Close(); err != nil {
		t.Fatal(err)
	}

	metaDB, err := db.Open(filepath.Join(work, ".tome", "meta.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, metaDB); err != nil {
		t.Fatal(err)
	}
	if err := metaDB.Close(); err != nil {
		t.Fatal(err)
	}

	r, err := Open(work)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func writeFile(t *testing.T, r *Repo, rel, content string) {
	t.Helper()
	path := filepath.Join(r.Worktree, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
}

func status(t *testing.T, r *Repo) []Change {
	t.Helper()
	changes, err := r.Status(context.Background(), StatusOptions{})
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	return changes
}

func expectChanges(t *testing.T, got, want []Change) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changes\n got: %+v\nwant: %+v", got, want)
	}
}

// seedHead writes a commit and ref from the current stat index so tests can
// exercise comparisons against an existing snapshot.
func seedHead(t *testing.T, r *Repo) {
	t.Helper()
	ctx := context.Background()

	index, err := db.LoadWorkIndex(ctx, r.meta)
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]meta.Entry, 0, len(index))
	for _, e := range index {
		entry := meta.Entry{File: e.FileHash, Mode: e.Mode, Path: e.Path, Size: e.Size}
		if e.MTimeNS != 0 {
			mtime := time.Unix(0, e.MTimeNS).UTC()
			entry.MTime = &mtime
		}
		entries = append(entries, entry)
	}

	manifest := meta.Manifest{Entries: entries, Schema: meta.SchemaVersion}
	_, manifestHash, err := manifest.Encode()
	if err != nil {
		t.Fatal(err)
	}

	commit := meta.Commit{
		Author:    meta.Author{Name: r.Config.Author.Name, Email: r.Config.Author.Email},
		CreatedAt: time.Now().UTC(),
		Manifest:  manifestHash,
		Message:   "seed",
		Schema:    meta.SchemaVersion,
	}
	_, commitHash, err := commit.Encode()
	if err != nil {
		t.Fatal(err)
	}

	tx, err := r.repoDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"INSERT INTO manifests (hash, entry_count) VALUES (?, ?)", manifestHash, len(entries)); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		var mtime any
		if e.MTime != nil {
			mtime = e.MTime.UnixNano()
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO manifest_entries
				(manifest_hash, path, path_fold, file_hash, size, mtime_ns, mode)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			manifestHash, e.Path, worktree.FoldPath(e.Path), e.File, e.Size, mtime, e.Mode); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO commits
			(hash, parent_hash, manifest_hash, author_name, author_email, message, created_at_ns)
		VALUES (?, NULL, ?, ?, ?, ?, ?)`,
		commitHash, manifestHash, commit.Author.Name, commit.Author.Email, commit.Message,
		commit.CreatedAt.UnixNano()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT OR REPLACE INTO refs (name, commit_hash, rev, updated_at_ns)
		VALUES (?, ?, 1, ?)`, BranchMain, commitHash, time.Now().UnixNano()); err != nil {
		t.Fatal(err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestStatusCleanEmptyRepo(t *testing.T) {
	r := newTestRepo(t)
	expectChanges(t, status(t, r), nil)
}

func TestStatusLifecycle(t *testing.T) {
	r := newTestRepo(t)
	writeFile(t, r, "a.txt", "one")
	writeFile(t, r, "b.txt", "two")

	expectChanges(t, status(t, r), []Change{
		{Path: "a.txt", Kind: ChangeAdded},
		{Path: "b.txt", Kind: ChangeAdded},
	})

	seedHead(t, r)
	expectChanges(t, status(t, r), nil)

	index, err := db.LoadWorkIndex(context.Background(), r.meta)
	if err != nil {
		t.Fatal(err)
	}
	oldMTime := time.Unix(0, index["a.txt"].MTimeNS)

	time.Sleep(50 * time.Millisecond)
	writeFile(t, r, "a.txt", "ONE")
	path := filepath.Join(r.Worktree, "a.txt")
	if err := os.Chtimes(path, oldMTime, oldMTime); err != nil {
		t.Fatal(err)
	}

	expectChanges(t, status(t, r), []Change{
		{Path: "a.txt", Kind: ChangeModified},
	})

	index, err = db.LoadWorkIndex(context.Background(), r.meta)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := index["a.txt"].FileHash, hash.Bytes([]byte("ONE")); got != want {
		t.Fatalf("indexed hash %s, want %s", got, want)
	}

	seedHead(t, r)
	expectChanges(t, status(t, r), nil)

	writeFile(t, r, "c.txt", "three")
	if err := os.Remove(filepath.Join(r.Worktree, "b.txt")); err != nil {
		t.Fatal(err)
	}
	expectChanges(t, status(t, r), []Change{
		{Path: "b.txt", Kind: ChangeDeleted},
		{Path: "c.txt", Kind: ChangeAdded},
	})
}

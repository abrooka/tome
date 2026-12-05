package repo

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/hash"
)

func TestMigrateRemote(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	r.Config.Chunk.Threshold = 4
	r.Config.Chunk.Size = 4

	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "big.bin", "0123456789")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	old := r.RemotePath()

	dest := filepath.Join(t.TempDir(), "new-remote")
	result, err := r.MigrateRemote(ctx, dest)
	if err != nil {
		t.Fatalf("MigrateRemote: %v", err)
	}
	if result.Copied == 0 || !result.MetadataCopied {
		t.Fatalf("result = %+v", result)
	}
	if r.RemotePath() != dest {
		t.Errorf("remote path = %q, want %q", r.RemotePath(), dest)
	}

	cfg, err := config.Load(filepath.Join(r.Worktree, ".tome", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Remote.Path != dest {
		t.Errorf("saved remote path = %q, want %q", cfg.Remote.Path, dest)
	}
	expectChanges(t, status(t, r), nil)

	report, err := r.Verify(ctx)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("issues = %v", report.Issues)
	}

	r.Config.Chunk.Threshold = config.DefaultChunkThreshold
	writeFile(t, r, "b.txt", "second")
	if _, err := r.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatalf("commit after migrate: %v", err)
	}
	newSum := hash.Bytes([]byte("second"))
	if _, err := os.Stat(filepath.Join(dest, "objects", newSum[:2], newSum)); err != nil {
		t.Errorf("new object not in migrated remote: %v", err)
	}
	if _, err := os.Stat(filepath.Join(old, "objects", newSum[:2], newSum)); !os.IsNotExist(err) {
		t.Errorf("old remote was modified: %v", err)
	}

	out := t.TempDir()
	if _, err := r.Export(ctx, BranchMain, out, ExportOptions{}); err != nil {
		t.Fatalf("export: %v", err)
	}
	if got := readDirFile(t, out, "big.bin"); got != "0123456789" {
		t.Errorf("exported content = %q", got)
	}
}

func TestMigrateRemoteResumesExistingObjects(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	old := r.RemotePath()
	key, data := firstObject(t, old)
	total := countObjects(t, old)
	dest := filepath.Join(t.TempDir(), "new-remote")
	writeObjectFile(t, dest, key, data)

	result, err := r.MigrateRemote(ctx, dest)
	if err != nil {
		t.Fatalf("MigrateRemote: %v", err)
	}
	if result.Skipped != 1 {
		t.Errorf("skipped = %d, want 1", result.Skipped)
	}
	if result.Copied != total-1 {
		t.Errorf("copied = %d, want %d", result.Copied, total-1)
	}
	if r.RemotePath() != dest {
		t.Errorf("remote path = %q, want %q", r.RemotePath(), dest)
	}
}

func TestMigrateRemoteRejectsCorruptObject(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	key, data := firstObject(t, r.RemotePath())
	dest := filepath.Join(t.TempDir(), "new-remote")
	writeObjectFile(t, dest, key, bytes.Repeat([]byte("X"), len(data)))

	if _, err := r.MigrateRemote(ctx, dest); err == nil {
		t.Fatal("expected hash mismatch error")
	}
	if r.RemotePath() == dest {
		t.Error("config switched to a corrupt destination")
	}
}

func TestMigrateRemoteRejectsInvalidDestinations(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	if _, err := r.MigrateRemote(ctx, r.RemotePath()); err == nil {
		t.Error("expected current-remote rejection")
	}
	if _, err := r.MigrateRemote(ctx, filepath.Join(r.Worktree, "assets")); err == nil {
		t.Error("expected work-tree rejection")
	}

	busy := t.TempDir()
	if err := os.WriteFile(filepath.Join(busy, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.MigrateRemote(ctx, busy); err == nil {
		t.Error("expected non-empty destination rejection")
	}

	other := filepath.Join(t.TempDir(), "other")
	if err := os.MkdirAll(filepath.Join(other, "_meta"), 0o755); err != nil {
		t.Fatal(err)
	}
	otherDB, err := db.Open(filepath.Join(other, "_meta", "repo.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, otherDB); err != nil {
		t.Fatal(err)
	}
	if err := db.InitRepo(ctx, otherDB, db.RepoOptions{
		RepoID:         "other",
		Chunker:        "fixed",
		ChunkThreshold: config.DefaultChunkThreshold,
		ChunkSize:      config.DefaultChunkSize,
		FormatVersion:  1,
		CreatedAtNS:    time.Now().UnixNano(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := otherDB.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.MigrateRemote(ctx, other); err == nil {
		t.Error("expected foreign-repository rejection")
	}
}

func firstObject(t *testing.T, root string) (string, []byte) {
	t.Helper()
	var key string
	err := filepath.WalkDir(filepath.Join(root, "objects"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || key != "" {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		key = filepath.ToSlash(rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if key == "" {
		t.Fatal("no objects found")
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(key)))
	if err != nil {
		t.Fatal(err)
	}
	return key, data
}

func writeObjectFile(t *testing.T, root, key string, data []byte) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func countObjects(t *testing.T, root string) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "objects"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, "objects", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		n += len(files)
	}
	return n
}

func TestMigrateReportsProgress(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	var updates []MigrateProgress
	r.MigrateProgress = func(p MigrateProgress) { updates = append(updates, p) }
	dest := filepath.Join(t.TempDir(), "new-remote")
	if _, err := r.MigrateRemote(ctx, dest); err != nil {
		t.Fatalf("MigrateRemote: %v", err)
	}

	total := countObjects(t, dest)
	if len(updates) != total {
		t.Fatalf("updates = %d, want one per object (%d)", len(updates), total)
	}
	last := updates[len(updates)-1]
	if last.Objects != total || last.Total != total || last.Bytes == 0 {
		t.Errorf("last update = %+v, want %d/%d objects and copied bytes", last, total, total)
	}
	for _, p := range updates {
		if p.Total != total {
			t.Fatalf("update = %+v, want total %d", p, total)
		}
	}
}

func TestMigrateDryRun(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	total := countObjects(t, r.RemotePath())

	dest := filepath.Join(t.TempDir(), "new-remote")
	plan, err := r.MigrateDryRun(ctx, dest)
	if err != nil {
		t.Fatalf("MigrateDryRun: %v", err)
	}
	if plan.Objects != total || plan.Present != 0 || plan.Bytes == 0 || !plan.Metadata {
		t.Errorf("plan = %+v, want %d objects and metadata", plan, total)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("dry run touched the destination: %v", err)
	}

	key, data := firstObject(t, r.RemotePath())
	writeObjectFile(t, dest, key, data)
	plan, err = r.MigrateDryRun(ctx, dest)
	if err != nil {
		t.Fatalf("MigrateDryRun after partial copy: %v", err)
	}
	if plan.Present != 1 || plan.Objects != total-1 {
		t.Errorf("plan = %+v, want 1 present and %d to copy", plan, total-1)
	}
	if r.RemotePath() == dest {
		t.Error("dry run moved the working copy")
	}
}

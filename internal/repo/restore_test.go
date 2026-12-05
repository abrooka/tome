package repo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestoreWritesSnapshotFile(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "one")
	root, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	writeFile(t, r, "a.txt", "local")
	err = r.Restore(ctx, "main", "a.txt", false)
	if err == nil || !strings.Contains(err.Error(), "local changes") {
		t.Fatalf("restore over local change error = %v", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "local" {
		t.Errorf("a.txt = %q after refused restore", got)
	}

	if err := r.Restore(ctx, root[:8], "a.txt", true); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "one" {
		t.Errorf("a.txt = %q", got)
	}
	expectChanges(t, status(t, r), nil)

	if err := r.Restore(ctx, "main", "a.txt", false); err != nil {
		t.Errorf("restore of matching file: %v", err)
	}
}

func TestRestoreRecreatesDeletedFile(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "dir/b.txt", "beta")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.Worktree, "dir", "b.txt")); err != nil {
		t.Fatal(err)
	}

	if err := r.Restore(ctx, "main", "dir/b.txt", false); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := readWorkFile(t, r, "dir/b.txt"); got != "beta" {
		t.Errorf("dir/b.txt = %q", got)
	}
	expectChanges(t, status(t, r), nil)

	err := r.Restore(ctx, "main", "missing.txt", true)
	if err == nil || !strings.Contains(err.Error(), `"missing.txt" is not in commit`) {
		t.Errorf("missing path error = %v", err)
	}
}

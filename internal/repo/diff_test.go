package repo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDiffWorkTreeAgainstHead(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "one")
	writeFile(t, r, "dir/b.txt", "beta")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r, "a.txt", "one two")
	if err := os.Remove(filepath.Join(r.Worktree, "dir", "b.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "c.txt", "x")

	entries, err := r.Diff(ctx, "main", "")
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0] != (DiffEntry{Path: "a.txt", Kind: ChangeModified, OldSize: 3, NewSize: 7}) {
		t.Errorf("a.txt = %+v", entries[0])
	}
	if entries[1] != (DiffEntry{Path: "c.txt", Kind: ChangeAdded, NewSize: 1}) {
		t.Errorf("c.txt = %+v", entries[1])
	}
	if entries[2] != (DiffEntry{Path: "dir/b.txt", Kind: ChangeDeleted, OldSize: 4}) {
		t.Errorf("dir/b.txt = %+v", entries[2])
	}
}

func TestDiffTwoCommits(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "one")
	first, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "two")
	writeFile(t, r, "b.txt", "new")
	second, err := r.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	entries, err := r.Diff(ctx, first[:8], second[:8])
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0] != (DiffEntry{Path: "a.txt", Kind: ChangeModified, OldSize: 3, NewSize: 3}) {
		t.Errorf("a.txt = %+v", entries[0])
	}
	if entries[1] != (DiffEntry{Path: "b.txt", Kind: ChangeAdded, NewSize: 3}) {
		t.Errorf("b.txt = %+v", entries[1])
	}

	same, err := r.Diff(ctx, "main", second)
	if err != nil {
		t.Fatal(err)
	}
	if len(same) != 0 {
		t.Errorf("same-snapshot diff = %+v", same)
	}
}

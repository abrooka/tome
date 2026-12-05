package repo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSwitchReportsProgress(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "alt-alpha")
	writeFile(t, r, "b.bin", "alt-beta")
	if _, err := r.Commit(ctx, "alt work", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatal(err)
	}

	var updates []Progress
	r.Progress = func(p Progress) { updates = append(updates, p) }

	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(updates) != 2 {
		t.Fatalf("progress updates = %+v", updates)
	}
	last := updates[len(updates)-1]
	wantBytes := int64(len("alt-alpha") + len("alt-beta"))
	if last.Path != "b.bin" || last.Files != 2 || last.Total != 2 || last.Bytes != wantBytes {
		t.Errorf("last progress = %+v", last)
	}

	updates = nil
	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(updates) != 2 {
		t.Fatalf("progress updates = %+v", updates)
	}
	last = updates[len(updates)-1]
	if last.Path != "b.bin" || last.Files != 2 || last.Total != 2 || last.Bytes != int64(len("alpha")) {
		t.Errorf("delete progress = %+v", last)
	}
}

func TestRestoreReportsProgress(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.Worktree, "a.txt")); err != nil {
		t.Fatal(err)
	}

	var updates []Progress
	r.Progress = func(p Progress) { updates = append(updates, p) }

	if _, err := r.Restore(ctx, BranchMain, "a.txt", false); err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 {
		t.Fatalf("progress updates = %+v", updates)
	}
	got := updates[0]
	if got.Path != "a.txt" || got.Files != 1 || got.Total != 1 || got.Bytes != 5 {
		t.Errorf("progress = %+v", got)
	}
}

package repo

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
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
	_, err = r.Restore(ctx, "main", "a.txt", false)
	if err == nil || !strings.Contains(err.Error(), "local changes") {
		t.Fatalf("restore over local change error = %v", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "local" {
		t.Errorf("a.txt = %q after refused restore", got)
	}

	restored, err := r.Restore(ctx, root[:8], "a.txt", true)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(restored) != 1 || restored[0] != "a.txt" {
		t.Errorf("restored = %v", restored)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "one" {
		t.Errorf("a.txt = %q", got)
	}
	expectChanges(t, status(t, r), nil)

	if _, err := r.Restore(ctx, "main", "a.txt", false); err != nil {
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

	if _, err := r.Restore(ctx, "main", "dir/b.txt", false); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := readWorkFile(t, r, "dir/b.txt"); got != "beta" {
		t.Errorf("dir/b.txt = %q", got)
	}
	expectChanges(t, status(t, r), nil)

	_, err := r.Restore(ctx, "main", "missing.txt", true)
	if err == nil || !strings.Contains(err.Error(), `"missing.txt" is not in commit`) {
		t.Errorf("missing path error = %v", err)
	}
}

func TestRestoreDirectoryRestoresEveryFile(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "dir/a.txt", "alpha")
	writeFile(t, r, "dir/sub/b.txt", "beta")
	writeFile(t, r, "other.txt", "other")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(r.Worktree, "dir", "sub", "b.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "dir/a.txt", "local")

	_, err := r.Restore(ctx, "main", "dir", false)
	if err == nil || !strings.Contains(err.Error(), `"dir/a.txt" has local changes`) {
		t.Fatalf("directory restore error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "dir", "sub", "b.txt")); !os.IsNotExist(err) {
		t.Errorf("restore wrote files before validating every target")
	}

	restored, err := r.Restore(ctx, "main", "dir", true)
	if err != nil {
		t.Fatalf("Restore dir: %v", err)
	}
	want := []string{"dir/a.txt", "dir/sub/b.txt"}
	if !reflect.DeepEqual(restored, want) {
		t.Errorf("restored = %v, want %v", restored, want)
	}
	if got := readWorkFile(t, r, "dir/a.txt"); got != "alpha" {
		t.Errorf("dir/a.txt = %q", got)
	}
	if got := readWorkFile(t, r, "dir/sub/b.txt"); got != "beta" {
		t.Errorf("dir/sub/b.txt = %q", got)
	}
	expectChanges(t, status(t, r), nil)

	_, err = r.Restore(ctx, "main", "nosuchdir", true)
	if err == nil || !strings.Contains(err.Error(), `"nosuchdir" is not in commit`) {
		t.Errorf("missing directory error = %v", err)
	}
}

func TestRestoreDryRunClassifiesTargets(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "dir/a.txt", "one")
	writeFile(t, r, "dir/b.txt", "two")
	writeFile(t, r, "dir/same.txt", "same")
	root, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.Worktree, "dir", "a.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "dir/b.txt", "local")

	plan, err := r.RestoreDryRun(ctx, "main", "dir", false)
	if err != nil {
		t.Fatalf("RestoreDryRun: %v", err)
	}
	if plan.CommitHash != root {
		t.Errorf("commit = %q, want %q", plan.CommitHash, root)
	}
	if want := []string{"dir/a.txt"}; !reflect.DeepEqual(plan.Files, want) {
		t.Errorf("files = %v, want %v", plan.Files, want)
	}
	if want := []string{"dir/b.txt"}; !reflect.DeepEqual(plan.Blocked, want) {
		t.Errorf("blocked = %v, want %v", plan.Blocked, want)
	}
	if want := []string{"dir/same.txt"}; !reflect.DeepEqual(plan.Unchanged, want) {
		t.Errorf("unchanged = %v, want %v", plan.Unchanged, want)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "dir", "a.txt")); !os.IsNotExist(err) {
		t.Errorf("dry run wrote dir/a.txt")
	}
	if got := readWorkFile(t, r, "dir/b.txt"); got != "local" {
		t.Errorf("dry run changed dir/b.txt to %q", got)
	}

	plan, err = r.RestoreDryRun(ctx, "main", "dir", true)
	if err != nil {
		t.Fatalf("forced RestoreDryRun: %v", err)
	}
	if want := []string{"dir/a.txt", "dir/b.txt"}; !reflect.DeepEqual(plan.Files, want) {
		t.Errorf("forced files = %v, want %v", plan.Files, want)
	}
	if len(plan.Blocked) != 0 {
		t.Errorf("forced blocked = %v", plan.Blocked)
	}

	if _, err := r.RestoreDryRun(ctx, "main", "nosuch", true); err == nil ||
		!strings.Contains(err.Error(), `"nosuch" is not in commit`) {
		t.Errorf("missing path error = %v", err)
	}
}

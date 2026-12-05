package repo

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// putCacheEntry writes a synthetic object into the local cache and sets its
// modification time.
func putCacheEntry(t *testing.T, r *Repo, hash, content string, mod time.Time) string {
	t.Helper()
	dir := filepath.Join(r.Worktree, ".tome", "objects", hash[:2])
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, hash)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTrimCacheBoundsOldestFirst(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "keep.txt", "0123456789")
	if _, err := r.Commit(ctx, "keep", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	var shown bytes.Buffer
	if err := r.Show(ctx, "main", "keep.txt", &shown); err != nil {
		t.Fatalf("show: %v", err)
	}

	old := strings.Repeat("1", 64)
	newer := strings.Repeat("2", 64)
	oldPath := putCacheEntry(t, r, old, "abcde", time.Now().Add(-2*time.Hour))
	newPath := putCacheEntry(t, r, newer, "fghij", time.Now().Add(-time.Hour))

	trim, err := r.TrimCache(ctx, 15, false)
	if err != nil {
		t.Fatalf("trim: %v", err)
	}
	if trim.Removed != 1 || trim.RemovedBytes != 5 || trim.Remaining != 2 || trim.RemainingBytes != 15 {
		t.Fatalf("trim = %+v, want the oldest entry removed", trim)
	}
	if _, err := os.Stat(oldPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("oldest entry still cached")
	}
	if _, err := os.Stat(newPath); err != nil {
		t.Errorf("newer entry removed: %v", err)
	}

	trim, err = r.TrimCache(ctx, 1, false)
	if err != nil {
		t.Fatalf("trim: %v", err)
	}
	if trim.Removed != 1 || trim.Remaining != 1 || trim.RemainingBytes != 10 {
		t.Fatalf("second trim = %+v, want only ref-reachable content kept", trim)
	}
	if _, err := os.Stat(newPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("newer entry still cached")
	}
	assertCacheContent(t, r, "0123456789")

	dry := strings.Repeat("3", 64)
	dryPath := putCacheEntry(t, r, dry, "x", time.Now())
	trim, err = r.TrimCache(ctx, 0, true)
	if err != nil {
		t.Fatalf("dry-run trim: %v", err)
	}
	if !trim.DryRun || trim.Removed != 1 || trim.RemainingBytes != 10 {
		t.Fatalf("dry-run trim = %+v", trim)
	}
	if _, err := os.Stat(dryPath); err != nil {
		t.Errorf("dry-run removed an entry: %v", err)
	}

	trim, err = r.TrimCache(ctx, 0, false)
	if err != nil {
		t.Fatalf("trim: %v", err)
	}
	if trim.Removed != 1 || trim.Remaining != 1 {
		t.Fatalf("trim = %+v", trim)
	}
	assertCacheContent(t, r, "0123456789")
}

// assertCacheContent checks that the cache holds exactly one object with the
// given content.
func assertCacheContent(t *testing.T, r *Repo, want string) {
	t.Helper()
	files, err := r.cacheFiles()
	if err != nil {
		t.Fatalf("cache files: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("cached files = %d, want 1", len(files))
	}
	data, err := os.ReadFile(files[0].path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != want {
		t.Errorf("cached content = %q, want %q", data, want)
	}
}

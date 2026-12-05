package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/repo"
	"github.com/abrooka/tome/internal/server"
)

func TestRunGCBoundsCache(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	remote := filepath.Join(root, "remote")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := runInit(ctx, io.Discard, work, initOptions{mode: "local", remote: remote}); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, "keep.txt"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := repo.Open(work)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "keep", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Show(ctx, "main", "keep.txt", io.Discard); err != nil {
		t.Fatalf("show: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	stale := strings.Repeat("a", 64)
	staleDir := filepath.Join(work, ".tome", "objects", stale[:2])
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stalePath := filepath.Join(staleDir, stale)
	if err := os.WriteFile(stalePath, []byte("abcde"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runGC(ctx, &out, io.Discard, work, true, time.Hour, 10, true); err != nil {
		t.Fatalf("gc --dry-run --json: %v", err)
	}
	var plan gcJSON
	if err := json.NewDecoder(&out).Decode(&plan); err != nil {
		t.Fatalf("decode gc JSON: %v", err)
	}
	if !plan.DryRun || plan.Server != nil || plan.Cache.Removed != 1 ||
		plan.Cache.RemovedBytes != 5 || plan.Cache.Remaining != 1 || plan.Cache.RemainingBytes != 10 {
		t.Errorf("gc JSON plan = %+v", plan)
	}
	if _, err := os.Stat(stalePath); err != nil {
		t.Fatalf("dry run removed the stale entry: %v", err)
	}

	out.Reset()
	var progress bytes.Buffer
	if err := runGC(ctx, &out, &progress, work, false, time.Hour, 10, false); err != nil {
		t.Fatalf("gc: %v", err)
	}
	if !strings.Contains(out.String(), "removed 1 cached objects (5 bytes), 1 remain (10 bytes)") {
		t.Errorf("gc output = %q", out.String())
	}
	if !strings.Contains(progress.String(), "gc: evicted 1/1 cached objects, 5 bytes") {
		t.Errorf("gc progress = %q", progress.String())
	}
	if _, err := os.Stat(stalePath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stale cache entry still exists")
	}

	out.Reset()
	if err := runGC(ctx, &out, io.Discard, work, false, time.Hour, -1, false); err == nil ||
		!strings.Contains(err.Error(), "must not be negative") {
		t.Errorf("negative max-size error = %v", err)
	}
}

func TestRunGCTrimsLocalCacheInServerMode(t *testing.T) {
	root := t.TempDir()
	srv, err := server.New("test", filepath.Join(root, "storage"), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runInit(ctx, io.Discard, src, initOptions{
		mode: "server", endpoint: ts.URL, repo: "demo",
	}); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "asset.bin"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := repo.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "first", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := r.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	stale := strings.Repeat("b", 64)
	staleDir := filepath.Join(src, ".tome", "objects", stale[:2])
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stalePath := filepath.Join(staleDir, stale)
	if err := os.WriteFile(stalePath, []byte("xyz"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	var progress bytes.Buffer
	if err := runGC(ctx, &out, &progress, src, false, time.Hour, 0, false); err != nil {
		t.Fatalf("gc: %v", err)
	}
	if !strings.Contains(out.String(), "on the server") ||
		!strings.Contains(out.String(), "removed 1 cached objects (3 bytes), 1 remain (7 bytes)") {
		t.Errorf("gc output = %q", out.String())
	}
	if !strings.Contains(progress.String(), "gc: evicted 1/1 cached objects, 3 bytes") {
		t.Errorf("gc progress = %q", progress.String())
	}
	if _, err := os.Stat(stalePath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stale cache entry still exists")
	}
	if got := countCacheFiles(t, filepath.Join(src, ".tome", "objects")); got != 1 {
		t.Errorf("cached files = %d, want the ref-reachable object kept", got)
	}

	out.Reset()
	if err := runGC(ctx, &out, io.Discard, src, false, time.Hour, 0, true); err != nil {
		t.Fatalf("gc --json: %v", err)
	}
	var report gcJSON
	if err := json.NewDecoder(&out).Decode(&report); err != nil {
		t.Fatalf("decode gc JSON: %v", err)
	}
	if report.Server == nil || report.Cache.Removed != 0 ||
		report.Cache.Remaining != 1 || report.Cache.RemainingBytes != 7 {
		t.Errorf("gc JSON after trim = %+v", report)
	}
}

func countCacheFiles(t *testing.T, root string) int {
	t.Helper()
	count := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && len(d.Name()) == 64 {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

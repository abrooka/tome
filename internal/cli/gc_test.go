package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/repo"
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
	if err := runGC(ctx, &out, work, false, time.Hour, 10); err != nil {
		t.Fatalf("gc: %v", err)
	}
	if !strings.Contains(out.String(), "removed 1 cached objects (5 bytes), 1 remain (10 bytes)") {
		t.Errorf("gc output = %q", out.String())
	}
	if _, err := os.Stat(stalePath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stale cache entry still exists")
	}

	out.Reset()
	if err := runGC(ctx, &out, work, false, time.Hour, -1); err == nil ||
		!strings.Contains(err.Error(), "must not be negative") {
		t.Errorf("negative max-size error = %v", err)
	}
}

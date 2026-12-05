package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/repo"
)

func TestRunLogAtCommit(t *testing.T) {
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
	r, err := repo.Open(work)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := r.Commit(ctx, "first", repo.CommitOptions{})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("beta"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "second", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runLog(ctx, &out, work, "", 1); err != nil {
		t.Fatalf("log: %v", err)
	}
	if !strings.Contains(out.String(), "second") || strings.Contains(out.String(), "first") {
		t.Errorf("limited log = %q", out.String())
	}

	out.Reset()
	if err := runLog(ctx, &out, work, first[:8], 0); err != nil {
		t.Fatalf("log at commit: %v", err)
	}
	if !strings.Contains(out.String(), "first") || strings.Contains(out.String(), "second") {
		t.Errorf("log at prefix = %q", out.String())
	}

	if err := runLog(ctx, io.Discard, work, "nosuchbranch", 0); err == nil ||
		!strings.Contains(err.Error(), "unknown commit") {
		t.Errorf("missing ref error = %v", err)
	}
}

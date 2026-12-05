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

func TestRunRestore(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "first", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := runRestore(ctx, io.Discard, work, "main:a.txt", false); err == nil ||
		!strings.Contains(err.Error(), "local changes") {
		t.Errorf("restore without force error = %v", err)
	}

	var out bytes.Buffer
	if err := runRestore(ctx, &out, work, "main:a.txt", true); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if out.String() != "restored a.txt\n" {
		t.Errorf("output = %q", out.String())
	}
	data, err := os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "one" {
		t.Errorf("content = %q", data)
	}

	if err := runRestore(ctx, io.Discard, work, "no-colon", true); err == nil ||
		!strings.Contains(err.Error(), "expected <commit>:<path>") {
		t.Errorf("bad spec error = %v", err)
	}
}

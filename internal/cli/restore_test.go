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

	var out bytes.Buffer
	if err := runRestore(ctx, &out, work, "main:a.txt", false, true); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !strings.Contains(out.String(), "would restore 0 files from ") ||
		!strings.Contains(out.String(), "1 file blocked by local changes") ||
		!strings.Contains(out.String(), "  a.txt\n") {
		t.Errorf("dry run output = %q", out.String())
	}
	data, err := os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "local" {
		t.Errorf("dry run wrote %q", data)
	}

	if err := runRestore(ctx, io.Discard, work, "main:a.txt", false, false); err == nil ||
		!strings.Contains(err.Error(), "local changes") {
		t.Errorf("restore without force error = %v", err)
	}

	out.Reset()
	if err := runRestore(ctx, &out, work, "main:a.txt", true, true); err != nil {
		t.Fatalf("forced dry run: %v", err)
	}
	if !strings.Contains(out.String(), "would restore 1 file from ") ||
		!strings.Contains(out.String(), "  a.txt\n") ||
		strings.Contains(out.String(), "blocked") {
		t.Errorf("forced dry run output = %q", out.String())
	}
	data, err = os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "local" {
		t.Errorf("forced dry run wrote %q", data)
	}

	out.Reset()
	if err := runRestore(ctx, &out, work, "main:a.txt", true, false); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if out.String() != "restored a.txt\n" {
		t.Errorf("output = %q", out.String())
	}
	data, err = os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "one" {
		t.Errorf("content = %q", data)
	}

	if err := runRestore(ctx, io.Discard, work, "no-colon", true, false); err == nil ||
		!strings.Contains(err.Error(), "expected <commit>:<path>") {
		t.Errorf("bad spec error = %v", err)
	}
}

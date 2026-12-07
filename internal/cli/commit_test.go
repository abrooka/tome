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

func TestCommitPrintsProgress(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(work)
	var out, progress bytes.Buffer
	cmd := newCommitCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&progress)
	cmd.SetArgs([]string{"-m", "first"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if !strings.Contains(out.String(), "[main ") {
		t.Errorf("commit output = %q", out.String())
	}
	if !strings.Contains(progress.String(), "scan a.txt: 1/1 files hashed, 5 bytes hashed") {
		t.Errorf("commit scan progress = %q", progress.String())
	}
	if !strings.Contains(progress.String(), "commit a.txt: 1/1 files, 5 bytes staged") {
		t.Errorf("commit progress = %q", progress.String())
	}
}

func TestCommitSelectionFile(t *testing.T) {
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
	for name, content := range map[string]string{"a.txt": "alpha", "b.txt": "beta"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	selection := filepath.Join(work, ".tome", "selection.json")
	if err := os.WriteFile(selection, []byte(`{"selected":["a.txt"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(work)
	cmd := newCommitCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"-m", "partial", "--selection-file", selection})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	r, err := repo.Open(work)
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	defer func() { _ = r.Close() }()

	changes, err := r.Status(ctx, repo.StatusOptions{})
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if len(changes) != 1 || changes[0].Path != "b.txt" || changes[0].Kind != repo.ChangeAdded {
		t.Fatalf("changes = %+v, want only b.txt added", changes)
	}
}

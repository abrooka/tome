package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

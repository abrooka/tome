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

func TestRunLS(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(work, "asset.bin"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := repo.Open(work)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "first", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runLS(ctx, &out, work, "main", false); err != nil {
		t.Fatalf("ls: %v", err)
	}
	if got := out.String(); got != "7\tasset.bin\n" {
		t.Errorf("output = %q", got)
	}

	out.Reset()
	if err := runLS(ctx, &out, work, "main", true); err != nil {
		t.Fatalf("ls json: %v", err)
	}
	wantJSON := `[
  {
    "path": "asset.bin",
    "size": 7
  }
]
`
	if got := out.String(); got != wantJSON {
		t.Errorf("json output = %q", got)
	}

	out.Reset()
	if err := runLS(ctx, &out, work, "missing", false); err == nil ||
		!strings.Contains(err.Error(), "unknown commit") {
		t.Errorf("unknown ref error = %v", err)
	}
}

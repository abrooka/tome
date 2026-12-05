package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/abrooka/tome/internal/repo"
)

func TestRunDiff(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("one"), 0o644); err != nil {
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
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("one two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runDiff(ctx, &out, work, nil, false); err != nil {
		t.Fatalf("diff: %v", err)
	}
	if got := out.String(); got != "M\t3 -> 7\ta.txt\nA\t1\tnew.txt\n" {
		t.Errorf("output = %q", got)
	}

	out.Reset()
	if err := runDiff(ctx, &out, work, nil, true); err != nil {
		t.Fatalf("diff json: %v", err)
	}
	wantJSON := `[
  {
    "path": "a.txt",
    "kind": "modified",
    "old_size": 3,
    "new_size": 7
  },
  {
    "path": "new.txt",
    "kind": "added",
    "new_size": 1
  }
]
`
	if got := out.String(); got != wantJSON {
		t.Errorf("json output = %q", got)
	}

	out.Reset()
	if err := runDiff(ctx, &out, work, []string{"main", "main"}, false); err != nil {
		t.Fatalf("diff two snapshots: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("same-snapshot output = %q", out.String())
	}
}

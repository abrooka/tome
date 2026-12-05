package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/repo"
)

func TestListBranchesJSON(t *testing.T) {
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
	r, err := repo.Open(work)
	if err != nil {
		t.Fatal(err)
	}
	head, err := r.Commit(ctx, "first", repo.CommitOptions{})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatalf("create branch: %v", err)
	}

	var out bytes.Buffer
	if err := listBranches(ctx, &out, r, true); err != nil {
		t.Fatalf("list json: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var branches []branchJSON
	if err := json.Unmarshal(out.Bytes(), &branches); err != nil {
		t.Fatalf("decode branches json: %v", err)
	}
	if len(branches) != 2 || branches[0].Name != "alt" || branches[1].Name != "main" {
		t.Fatalf("branches = %+v", branches)
	}
	if branches[0].Current || !branches[1].Current || branches[1].Commit != head {
		t.Errorf("branches = %+v", branches)
	}
	for _, b := range branches {
		if _, err := time.Parse(time.RFC3339, b.UpdatedAt); err != nil {
			t.Errorf("branch %s updated_at %q: %v", b.Name, b.UpdatedAt, err)
		}
	}
}

package repo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/chunker"
	"github.com/abrooka/tome/internal/hash"
)

func TestCheckoutPopulatesObjectCache(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "beta")
	if _, err := r.Commit(ctx, "alt work", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(r.cachePath(hash.Bytes([]byte("alpha"))))
	if err != nil {
		t.Fatalf("alpha was not cached: %v", err)
	}
	if string(data) != "alpha" {
		t.Errorf("cached alpha = %q", data)
	}
}

func TestCheckoutUsesCachedObject(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "beta")
	if _, err := r.Commit(ctx, "alt work", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatal(err)
	}

	alpha := hash.Bytes([]byte("alpha"))
	if err := os.Remove(filepath.Join(r.RemotePath(), "objects", alpha[:2], alpha)); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r, "a.txt", "local edit")
	if err := r.Switch(ctx, "alt", SwitchOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatalf("switch without the remote object: %v", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "alpha" {
		t.Errorf("a.txt = %q", got)
	}
}

func TestChunkedCheckoutCachesChunks(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	r.Config.Chunk.Threshold = 4
	r.Config.Chunk.Size = 4

	writeFile(t, r, "big.bin", "0123456789")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "big.bin", "abcdefghij")
	if _, err := r.Commit(ctx, "alt work", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatal(err)
	}

	chunks, err := chunker.Split(strings.NewReader("0123456789"), 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 3 {
		t.Fatalf("split into %d chunks", len(chunks))
	}
	for i, c := range chunks {
		info, err := os.Stat(r.cachePath(c.Hash))
		if err != nil {
			t.Fatalf("chunk %d was not cached: %v", i, err)
		}
		if info.Size() != c.Size {
			t.Errorf("chunk %d size = %d, want %d", i, info.Size(), c.Size)
		}
	}
}

func TestGCPrunesObjectCache(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "keep.txt", "keep")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	keep := hash.Bytes([]byte("keep"))
	if err := os.MkdirAll(filepath.Dir(r.cachePath(keep)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.cachePath(keep), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	orphan := hash.Bytes([]byte("orphan"))
	if err := os.MkdirAll(filepath.Dir(r.cachePath(orphan)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.cachePath(orphan), []byte("orphan"), 0o644); err != nil {
		t.Fatal(err)
	}

	dry, err := r.GC(ctx, GCOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if dry.CacheObjects != 1 {
		t.Errorf("dry-run cache count = %d, want 1", dry.CacheObjects)
	}
	if _, err := os.Stat(r.cachePath(orphan)); err != nil {
		t.Errorf("dry-run removed a cached object: %v", err)
	}

	result, err := r.GC(ctx, GCOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.CacheObjects != 1 {
		t.Errorf("cache count = %d, want 1", result.CacheObjects)
	}
	if _, err := os.Stat(r.cachePath(orphan)); !os.IsNotExist(err) {
		t.Errorf("orphan cache object still present")
	}
	if _, err := os.Stat(r.cachePath(keep)); err != nil {
		t.Errorf("reachable cache object was pruned: %v", err)
	}
}

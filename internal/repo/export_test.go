package repo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportMaterializesCommit(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	r.Config.Chunk.Threshold = 4
	r.Config.Chunk.Size = 4

	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "dir/b.txt", "beta")
	writeFile(t, r, "big.bin", "0123456789")
	commitHash, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "out")
	var updates []Progress
	r.Progress = func(p Progress) { updates = append(updates, p) }
	count, err := r.Export(ctx, BranchMain, out, ExportOptions{})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if count != 3 {
		t.Errorf("exported %d files, want 3", count)
	}
	if len(updates) != 3 {
		t.Fatalf("progress updates = %+v", updates)
	}
	if last := updates[len(updates)-1]; last.Path != "dir/b.txt" || last.Files != 3 ||
		last.Total != 3 || last.Bytes != int64(len("alpha")+len("0123456789")+len("beta")) {
		t.Errorf("last progress = %+v", last)
	}
	if got := readDirFile(t, out, "a.txt"); got != "alpha" {
		t.Errorf("a.txt = %q", got)
	}
	if got := readDirFile(t, out, "dir/b.txt"); got != "beta" {
		t.Errorf("dir/b.txt = %q", got)
	}
	if got := readDirFile(t, out, "big.bin"); got != "0123456789" {
		t.Errorf("big.bin = %q", got)
	}

	byPrefix := filepath.Join(t.TempDir(), "by-prefix")
	if _, err := r.Export(ctx, strings.ToUpper(commitHash[:8]), byPrefix, ExportOptions{}); err != nil {
		t.Fatalf("Export by prefix: %v", err)
	}
	if got := readDirFile(t, byPrefix, "a.txt"); got != "alpha" {
		t.Errorf("prefix export a.txt = %q", got)
	}

	if _, err := r.Export(ctx, BranchMain, out, ExportOptions{}); !errors.Is(err, ErrExportDirNotEmpty) {
		t.Fatalf("export into non-empty dir error = %v, want ErrExportDirNotEmpty", err)
	}
	if _, err := r.Export(ctx, BranchMain, out, ExportOptions{Force: true}); err != nil {
		t.Fatalf("forced export: %v", err)
	}

	if _, err := r.Export(ctx, "deadbeef", filepath.Join(t.TempDir(), "missing"), ExportOptions{}); err == nil {
		t.Fatal("expected error for unknown target")
	}
}

func TestExportCleanRemovesExtraEntries(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "dir/keep.txt", "kept")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "out")
	if _, err := r.Export(ctx, BranchMain, out, ExportOptions{}); err != nil {
		t.Fatalf("Export: %v", err)
	}
	if err := os.WriteFile(filepath.Join(out, "extra.txt"), []byte("extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(out, "dir", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "dir", "nested", "junk.bin"), []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(out, "unrelated"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := r.Export(ctx, BranchMain, out, ExportOptions{Clean: true}); err != nil {
		t.Fatalf("clean export: %v", err)
	}
	for _, removed := range []string{"extra.txt", "dir/nested", "unrelated"} {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(removed))); !os.IsNotExist(err) {
			t.Errorf("%s survived clean export: %v", removed, err)
		}
	}
	if got := readDirFile(t, out, "a.txt"); got != "alpha" {
		t.Errorf("a.txt = %q", got)
	}
	if got := readDirFile(t, out, "dir/keep.txt"); got != "kept" {
		t.Errorf("dir/keep.txt = %q", got)
	}
}

func readDirFile(t *testing.T, dir, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

func TestExportDryRunClassifiesTarget(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "dir/b.txt", "beta")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "out")
	plan, err := r.ExportDryRun(ctx, BranchMain, out, ExportOptions{})
	if err != nil {
		t.Fatalf("ExportDryRun: %v", err)
	}
	if plan.Files != 2 || plan.Unchanged != 0 || plan.Blocked || plan.Removed != 0 {
		t.Errorf("fresh plan = %+v", plan)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("dry run created %s", out)
	}

	if _, err := r.Export(ctx, BranchMain, out, ExportOptions{}); err != nil {
		t.Fatalf("Export: %v", err)
	}
	plan, err = r.ExportDryRun(ctx, BranchMain, out, ExportOptions{})
	if err != nil {
		t.Fatalf("ExportDryRun after export: %v", err)
	}
	if plan.Files != 0 || plan.Unchanged != 2 || !plan.Blocked {
		t.Errorf("matching plan = %+v", plan)
	}
	plan, err = r.ExportDryRun(ctx, BranchMain, out, ExportOptions{Force: true})
	if err != nil {
		t.Fatalf("forced ExportDryRun: %v", err)
	}
	if plan.Blocked {
		t.Errorf("forced plan blocked = %+v", plan)
	}

	if err := os.WriteFile(filepath.Join(out, "a.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "extra.txt"), []byte("extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err = r.ExportDryRun(ctx, BranchMain, out, ExportOptions{Force: true, Clean: true})
	if err != nil {
		t.Fatalf("clean ExportDryRun: %v", err)
	}
	if plan.Files != 1 || plan.Unchanged != 1 || plan.Removed != 1 || plan.Blocked {
		t.Errorf("clean plan = %+v", plan)
	}
	if got := readDirFile(t, out, "a.txt"); got != "changed" {
		t.Errorf("dry run changed a.txt to %q", got)
	}
}

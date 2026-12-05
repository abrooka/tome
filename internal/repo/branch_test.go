package repo

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/server"
)

func TestDeleteBranch(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}

	if err := r.DeleteBranch(ctx, BranchMain, false); err == nil {
		t.Fatal("expected error deleting the current branch")
	}
	if err := r.DeleteBranch(ctx, "missing", false); err == nil {
		t.Fatal("expected error deleting a missing branch")
	}

	if err := r.DeleteBranch(ctx, "alt", false); err != nil {
		t.Fatalf("DeleteBranch: %v", err)
	}
	if _, err := db.GetRef(ctx, r.repoDB, "alt"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("alt ref still present: %v", err)
	}
	if _, err := db.GetRef(ctx, r.repoDB, BranchMain); err != nil {
		t.Fatalf("main ref lost: %v", err)
	}
}

func TestRenameBranch(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	first, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	if err := r.RenameBranch(ctx, "missing", "other"); err == nil {
		t.Fatal("expected error renaming a missing branch")
	}
	if err := r.RenameBranch(ctx, BranchMain, "bad name"); err == nil {
		t.Fatal("expected error for an invalid new name")
	}
	if err := r.RenameBranch(ctx, BranchMain, BranchMain); err == nil {
		t.Fatal("expected error for an unchanged name")
	}

	if err := r.RenameBranch(ctx, BranchMain, "trunk"); err != nil {
		t.Fatalf("RenameBranch: %v", err)
	}

	if r.Config.Branch != "trunk" {
		t.Errorf("in-memory branch = %q", r.Config.Branch)
	}
	if _, err := db.GetRef(ctx, r.repoDB, BranchMain); !errors.Is(err, db.ErrNotFound) {
		t.Errorf("main ref still present: %v", err)
	}
	ref, err := db.GetRef(ctx, r.repoDB, "trunk")
	if err != nil {
		t.Fatalf("trunk ref: %v", err)
	}
	if ref.CommitHash != first {
		t.Errorf("trunk points to %s, want %s", ref.CommitHash, first)
	}

	saved, err := config.Load(filepath.Join(r.Worktree, ".tome", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Branch != "trunk" {
		t.Errorf("saved branch = %q", saved.Branch)
	}
}

func TestRenameNonCurrentBranch(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "taken"); err != nil {
		t.Fatal(err)
	}

	if err := r.RenameBranch(ctx, "alt", "taken"); err == nil {
		t.Fatal("expected error renaming onto an existing branch")
	}
	if err := r.RenameBranch(ctx, "alt", "renamed"); err != nil {
		t.Fatalf("RenameBranch: %v", err)
	}
	if r.Config.Branch != BranchMain {
		t.Errorf("current branch changed to %q", r.Config.Branch)
	}
	saved, err := config.Load(filepath.Join(r.Worktree, ".tome", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Branch != BranchMain {
		t.Errorf("saved branch = %q", saved.Branch)
	}

	refs, err := r.Branches(ctx)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, ref.Name)
	}
	want := []string{BranchMain, "renamed", "taken"}
	if len(names) != len(want) {
		t.Fatalf("branches = %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("branches = %v, want %v", names, want)
		}
	}
}

func TestDeleteBranchRequiresForceForUniqueCommits(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "v1")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "v2")
	if _, err := r.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "main", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := r.DeleteBranch(ctx, "alt", false); err == nil ||
		!strings.Contains(err.Error(), "use --force") {
		t.Fatalf("delete error = %v", err)
	}
	if _, err := db.GetRef(ctx, r.repoDB, "alt"); err != nil {
		t.Fatalf("ref removed without force: %v", err)
	}
	if err := r.DeleteBranch(ctx, "alt", true); err != nil {
		t.Fatalf("forced delete: %v", err)
	}
}

func TestDeleteBranchKeptByUpstream(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	r, _ := newServerWorktree(t, ts.URL, "demo", "")
	ctx := context.Background()
	writeFile(t, r, "a.txt", "v1")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Push(ctx); err != nil {
		t.Fatalf("push main: %v", err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "v2")
	if _, err := r.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Push(ctx); err != nil {
		t.Fatalf("push alt: %v", err)
	}
	if err := r.Switch(ctx, "main", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := r.DeleteBranch(ctx, "alt", false); err != nil {
		t.Fatalf("delete pushed branch: %v", err)
	}
}

func TestBranchDeleteDryRun(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "v1")
	first, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	plan, err := r.BranchDeleteDryRun(ctx, "alt")
	if err != nil {
		t.Fatalf("BranchDeleteDryRun: %v", err)
	}
	if plan.Blocked || plan.CommitHash != first {
		t.Errorf("plan = %+v", plan)
	}

	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "v2")
	second, err := r.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "main", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	plan, err = r.BranchDeleteDryRun(ctx, "alt")
	if err != nil {
		t.Fatalf("BranchDeleteDryRun: %v", err)
	}
	if !plan.Blocked || plan.CommitHash != second {
		t.Errorf("plan = %+v", plan)
	}
	if _, err := db.GetRef(ctx, r.repoDB, "alt"); err != nil {
		t.Errorf("dry run removed the ref: %v", err)
	}

	if _, err := r.BranchDeleteDryRun(ctx, BranchMain); err == nil ||
		!strings.Contains(err.Error(), "current branch") {
		t.Errorf("current branch error = %v", err)
	}
	if _, err := r.BranchDeleteDryRun(ctx, "missing"); err == nil ||
		!strings.Contains(err.Error(), "does not exist") {
		t.Errorf("missing branch error = %v", err)
	}
}

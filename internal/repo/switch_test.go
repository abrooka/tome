package repo

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/server"
)

func TestBranchCreateAndList(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	if err := r.CreateBranch(ctx, "alt"); err == nil {
		t.Fatal("expected error creating branch before first commit")
	}
	if err := r.CreateBranch(ctx, "bad name"); err == nil {
		t.Fatal("expected error for invalid branch name")
	}

	writeFile(t, r, "a.txt", "alpha")
	first, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	if err := r.CreateBranch(ctx, "alt"); err == nil {
		t.Fatal("expected error creating duplicate branch")
	}

	refs, err := r.Branches(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2 || refs[0].Name != "alt" || refs[1].Name != BranchMain {
		t.Fatalf("refs = %+v", refs)
	}
	for _, ref := range refs {
		if ref.CommitHash != first {
			t.Errorf("branch %s points to %s, want %s", ref.Name, ref.CommitHash, first)
		}
	}
}

func TestSwitchRestoresContentAndTimes(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "dir/b.txt", "beta")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	origMTime, err := os.Stat(filepath.Join(r.Worktree, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}

	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r, "a.txt", "alt-alpha")
	if err := os.Remove(filepath.Join(r.Worktree, "dir", "b.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "c.txt", "gamma")
	if _, err := r.Commit(ctx, "alt work", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatalf("Switch to main: %v", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "alpha" {
		t.Errorf("a.txt = %q, want alpha", got)
	}
	if got := readWorkFile(t, r, "dir/b.txt"); got != "beta" {
		t.Errorf("dir/b.txt = %q, want beta", got)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "c.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("c.txt still exists after switch to main")
	}
	restored, err := os.Stat(filepath.Join(r.Worktree, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if diff := restored.ModTime().Sub(origMTime.ModTime()); diff > time.Millisecond || diff < -time.Millisecond {
		t.Errorf("mtime = %s, want %s", restored.ModTime(), origMTime.ModTime())
	}
	if r.Config.Branch != BranchMain {
		t.Errorf("branch = %q, want %q", r.Config.Branch, BranchMain)
	}
	expectChanges(t, status(t, r), nil)

	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatalf("Switch to alt: %v", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "alt-alpha" {
		t.Errorf("a.txt = %q, want alt-alpha", got)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "dir", "b.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dir/b.txt still exists after switch to alt")
	}
	if got := readWorkFile(t, r, "c.txt"); got != "gamma" {
		t.Errorf("c.txt = %q, want gamma", got)
	}
	if r.Config.Branch != "alt" {
		t.Errorf("branch = %q, want alt", r.Config.Branch)
	}
	expectChanges(t, status(t, r), nil)

	saved, err := config.Load(filepath.Join(r.Worktree, ".tome", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Branch != "alt" {
		t.Errorf("saved branch = %q, want alt", saved.Branch)
	}

	if err := r.Switch(ctx, "alt", SwitchOptions{}); !errors.Is(err, ErrAlreadyOnBranch) {
		t.Errorf("switch to current branch error = %v, want ErrAlreadyOnBranch", err)
	}
}

func TestSwitchRefusesDirtyWithoutForce(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r, "a.txt", "dirty")
	if err := r.Switch(ctx, "alt", SwitchOptions{}); !errors.Is(err, ErrDirtyWorkTree) {
		t.Fatalf("switch error = %v, want ErrDirtyWorkTree", err)
	}
	if r.Config.Branch != BranchMain {
		t.Errorf("branch = %q, want %q", r.Config.Branch, BranchMain)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "dirty" {
		t.Errorf("a.txt = %q, want dirty", got)
	}

	if err := r.Switch(ctx, "alt", SwitchOptions{Force: true}); err != nil {
		t.Fatalf("forced switch: %v", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "alpha" {
		t.Errorf("a.txt = %q, want alpha", got)
	}
	expectChanges(t, status(t, r), nil)
}

func TestSwitchLeavesUnrelatedUntrackedFiles(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r, "notes.txt", "scratch")
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatalf("switch with untracked file: %v", err)
	}
	if got := readWorkFile(t, r, "notes.txt"); got != "scratch" {
		t.Errorf("notes.txt = %q, want scratch", got)
	}
	if r.Config.Branch != "alt" {
		t.Errorf("branch = %q, want alt", r.Config.Branch)
	}
}

func TestSwitchBlocksOnCollidingUntrackedFile(t *testing.T) {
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
	if err := os.Remove(filepath.Join(r.Worktree, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "drop a", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r, "a.txt", "untracked")
	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); !errors.Is(err, ErrDirtyWorkTree) {
		t.Fatalf("switch error = %v, want ErrDirtyWorkTree", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "untracked" {
		t.Errorf("a.txt = %q, want untracked", got)
	}
}

func TestSwitchAcceptsMatchingUntrackedFile(t *testing.T) {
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
	if err := os.Remove(filepath.Join(r.Worktree, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "drop a", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r, "a.txt", "alpha")
	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatalf("switch with matching untracked file: %v", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "alpha" {
		t.Errorf("a.txt = %q, want alpha", got)
	}
	if r.Config.Branch != BranchMain {
		t.Errorf("branch = %q, want %q", r.Config.Branch, BranchMain)
	}
}

func TestSwitchRestoresChunkedFiles(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	r.Config.Chunk.Threshold = 4
	r.Config.Chunk.Size = 4

	content := "0123456789"
	writeFile(t, r, "big.bin", content)
	if _, err := r.Commit(ctx, "main chunked", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(r.Worktree, "big.bin")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "small.txt", "x")
	if _, err := r.Commit(ctx, "alt small", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatalf("Switch to main: %v", err)
	}
	if got := readWorkFile(t, r, "big.bin"); got != content {
		t.Errorf("big.bin = %q, want %q", got, content)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "small.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("small.txt still exists after switch to main")
	}
	expectChanges(t, status(t, r), nil)

	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatalf("Switch to alt: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "big.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("big.bin still exists after switch to alt")
	}
	if got := readWorkFile(t, r, "small.txt"); got != "x" {
		t.Errorf("small.txt = %q, want x", got)
	}
	expectChanges(t, status(t, r), nil)
}

func readWorkFile(t *testing.T, r *Repo, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.Worktree, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

func TestSwitchDashReturnsToPreviousBranch(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "main")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatalf("Switch alt: %v", err)
	}
	writeFile(t, r, "b.txt", "alt")
	if _, err := r.Commit(ctx, "alt commit", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := r.Switch(ctx, "-", SwitchOptions{}); err != nil {
		t.Fatalf("Switch -: %v", err)
	}
	if r.Config.Branch != BranchMain || r.Config.PreviousBranch != "alt" {
		t.Errorf("branch = %q, previous = %q", r.Config.Branch, r.Config.PreviousBranch)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "main" {
		t.Errorf("a.txt = %q", got)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "b.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("b.txt still exists after switching back")
	}

	loaded, err := config.Load(filepath.Join(r.Worktree, ".tome", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Branch != BranchMain || loaded.PreviousBranch != "alt" {
		t.Errorf("saved branch = %q, previous = %q", loaded.Branch, loaded.PreviousBranch)
	}

	if err := r.Switch(ctx, "-", SwitchOptions{}); err != nil {
		t.Fatalf("Switch - again: %v", err)
	}
	if r.Config.Branch != "alt" {
		t.Errorf("branch = %q, want alt", r.Config.Branch)
	}
	if got := readWorkFile(t, r, "b.txt"); got != "alt" {
		t.Errorf("b.txt = %q", got)
	}
}

func TestSwitchDashWithoutPreviousBranch(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "main")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "-", SwitchOptions{}); !errors.Is(err, ErrNoPrevious) {
		t.Errorf("switch - error = %v", err)
	}
}

func TestSwitchDryRunReportsChanges(t *testing.T) {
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
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "v2")
	writeFile(t, r, "b.txt", "beta")
	second, err := r.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "main", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}

	plan, err := r.SwitchDryRun(ctx, "alt", false)
	if err != nil {
		t.Fatalf("SwitchDryRun: %v", err)
	}
	if plan.AlreadyOn || plan.Branch != "alt" || plan.Files != 2 ||
		plan.CommitHash != second || len(plan.Conflicts) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "v1" {
		t.Errorf("a.txt = %q after a dry run, want v1", got)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "b.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("b.txt appeared in the work tree after a dry run")
	}
	if r.Config.Branch != "main" {
		t.Errorf("branch = %q after a dry run, want main", r.Config.Branch)
	}
	if got := checkoutState(t, r); got != first {
		t.Errorf("checkout state = %s, want %s", got, first)
	}

	writeFile(t, r, "a.txt", "local")
	dirty, err := r.SwitchDryRun(ctx, "alt", false)
	if err != nil {
		t.Fatalf("dry run with local changes: %v", err)
	}
	if len(dirty.Conflicts) != 1 || dirty.Conflicts[0] != "a.txt" {
		t.Fatalf("conflicts = %v, want a.txt", dirty.Conflicts)
	}
	forced, err := r.SwitchDryRun(ctx, "alt", true)
	if err != nil {
		t.Fatalf("forced dry run: %v", err)
	}
	if len(forced.Conflicts) != 0 {
		t.Errorf("forced conflicts = %v, want none", forced.Conflicts)
	}
	writeFile(t, r, "a.txt", "v1")

	plan, err = r.SwitchDryRun(ctx, "main", false)
	if err != nil {
		t.Fatalf("dry run on the current branch: %v", err)
	}
	if !plan.AlreadyOn || plan.Branch != "main" {
		t.Errorf("current-branch plan = %+v", plan)
	}
	if _, err := r.SwitchDryRun(ctx, "nope", false); err == nil ||
		!strings.Contains(err.Error(), "does not exist") {
		t.Errorf("missing branch error = %v", err)
	}
}

func TestSwitchDryRunFetchesWithoutLocalRef(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	source, dir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, dir, "a.txt", "main")
	if _, err := source.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if err := source.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := source.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	serverWriteFile(t, dir, "a.txt", "alt")
	if _, err := source.Commit(ctx, "alt commit", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Push(ctx); err != nil {
		t.Fatal(err)
	}

	reader, readerDir := newServerWorktree(t, ts.URL, "demo", "")
	plan, err := reader.SwitchDryRun(ctx, "alt", false)
	if err != nil {
		t.Fatalf("SwitchDryRun: %v", err)
	}
	if plan.Branch != "alt" || plan.Files != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := db.GetRef(ctx, reader.repoDB, "alt"); !errors.Is(err, db.ErrNotFound) {
		t.Errorf("dry run created a local ref: %v", err)
	}
	if _, err := os.Stat(filepath.Join(readerDir, "a.txt")); !os.IsNotExist(err) {
		t.Errorf("dry run wrote a.txt: %v", err)
	}
	if err := reader.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if got := serverReadFile(t, readerDir, "a.txt"); got != "alt" {
		t.Errorf("a.txt = %q, want alt", got)
	}
}

func TestSwitchChecksOutUpstreamOnlyBranch(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	source, dir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, dir, "a.txt", "main")
	if _, err := source.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if err := source.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := source.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	serverWriteFile(t, dir, "alt.txt", "alt")
	if _, err := source.Commit(ctx, "alt commit", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Push(ctx); err != nil {
		t.Fatal(err)
	}

	reader, readerDir := newServerWorktree(t, ts.URL, "demo", "")
	if err := reader.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatalf("Switch alt: %v", err)
	}
	if reader.Config.Branch != "alt" {
		t.Errorf("branch = %q", reader.Config.Branch)
	}
	if got := serverReadFile(t, readerDir, "alt.txt"); got != "alt" {
		t.Errorf("alt.txt = %q", got)
	}
	if got := serverReadFile(t, readerDir, "a.txt"); got != "main" {
		t.Errorf("a.txt = %q", got)
	}
	expectChanges(t, status(t, reader), nil)

	if err := reader.Switch(ctx, "nosuchbranch", SwitchOptions{}); err == nil ||
		!strings.Contains(err.Error(), "does not exist") {
		t.Errorf("missing branch error = %v", err)
	}
}

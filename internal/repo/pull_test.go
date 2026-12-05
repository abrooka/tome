package repo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
)

// newSecondCopy creates a second working copy that shares the same remote.
func newSecondCopy(t *testing.T, base *Repo) *Repo {
	t.Helper()

	dir := filepath.Join(filepath.Dir(base.Worktree), "copy2")
	if err := os.MkdirAll(filepath.Join(dir, ".tome"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(base.Worktree, ".tome", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Save(filepath.Join(dir, ".tome", "config.toml"), cfg); err != nil {
		t.Fatal(err)
	}

	metaDB, err := db.Open(filepath.Join(dir, ".tome", "meta.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(context.Background(), metaDB); err != nil {
		t.Fatal(err)
	}
	if err := metaDB.Close(); err != nil {
		t.Fatal(err)
	}

	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func checkoutState(t *testing.T, r *Repo) string {
	t.Helper()
	state, err := db.GetCheckoutState(context.Background(), r.meta)
	if err != nil {
		t.Fatalf("checkout state: %v", err)
	}
	return state.CommitHash
}

func TestPullFastForwards(t *testing.T) {
	r1 := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r1, "a.txt", "v1")
	writeFile(t, r1, "dir/b.txt", "beta")
	first, err := r1.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := checkoutState(t, r1); got != first {
		t.Fatalf("checkout state = %s, want %s", got, first)
	}

	r2 := newSecondCopy(t, r1)
	if _, err := r2.Pull(ctx, PullOptions{Force: true}); err != nil {
		t.Fatalf("populate second copy: %v", err)
	}
	writeFile(t, r2, "a.txt", "v2")
	if err := os.Remove(filepath.Join(r2.Worktree, "dir", "b.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r2, "c.txt", "three")
	second, err := r2.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	result, err := r1.Pull(ctx, PullOptions{})
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if result.UpToDate || result.CommitHash != second {
		t.Fatalf("result = %+v, want update to %s", result, second)
	}
	if got := readWorkFile(t, r1, "a.txt"); got != "v2" {
		t.Errorf("a.txt = %q, want v2", got)
	}
	if got := readWorkFile(t, r1, "c.txt"); got != "three" {
		t.Errorf("c.txt = %q, want three", got)
	}
	if _, err := os.Stat(filepath.Join(r1.Worktree, "dir", "b.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dir/b.txt still exists after pull")
	}
	if got := checkoutState(t, r1); got != second {
		t.Errorf("checkout state = %s, want %s", got, second)
	}
	expectChanges(t, status(t, r1), nil)

	result, err = r1.Pull(ctx, PullOptions{})
	if err != nil {
		t.Fatalf("second Pull: %v", err)
	}
	if !result.UpToDate || result.CommitHash != second {
		t.Errorf("second result = %+v, want up to date at %s", result, second)
	}
}

func TestPullRefusesLocalChanges(t *testing.T) {
	r1 := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r1, "a.txt", "v1")
	first, err := r1.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	r2 := newSecondCopy(t, r1)
	writeFile(t, r2, "a.txt", "v2")
	second, err := r2.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	writeFile(t, r1, "a.txt", "local")
	if _, err := r1.Pull(ctx, PullOptions{}); !errors.Is(err, ErrDirtyWorkTree) {
		t.Fatalf("Pull error = %v, want ErrDirtyWorkTree", err)
	}
	if got := readWorkFile(t, r1, "a.txt"); got != "local" {
		t.Errorf("a.txt = %q, want local", got)
	}
	if got := checkoutState(t, r1); got != first {
		t.Errorf("checkout state = %s, want %s", got, first)
	}

	result, err := r1.Pull(ctx, PullOptions{Force: true})
	if err != nil {
		t.Fatalf("forced Pull: %v", err)
	}
	if result.CommitHash != second {
		t.Errorf("forced pull commit = %s, want %s", result.CommitHash, second)
	}
	if got := readWorkFile(t, r1, "a.txt"); got != "v2" {
		t.Errorf("a.txt = %q, want v2", got)
	}
	if got := checkoutState(t, r1); got != second {
		t.Errorf("checkout state = %s, want %s", got, second)
	}
	expectChanges(t, status(t, r1), nil)
}

func TestPullLeavesUnrelatedUntrackedFiles(t *testing.T) {
	r1 := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r1, "a.txt", "v1")
	if _, err := r1.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	r2 := newSecondCopy(t, r1)
	writeFile(t, r2, "a.txt", "v2")
	if _, err := r2.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r1, "notes.txt", "scratch")
	if _, err := r1.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("Pull with untracked file: %v", err)
	}
	if got := readWorkFile(t, r1, "a.txt"); got != "v2" {
		t.Errorf("a.txt = %q, want v2", got)
	}
	if got := readWorkFile(t, r1, "notes.txt"); got != "scratch" {
		t.Errorf("notes.txt = %q, want scratch", got)
	}
}

func TestPullBlocksOnCollidingUntrackedFile(t *testing.T) {
	r1 := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r1, "a.txt", "v1")
	if _, err := r1.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	r2 := newSecondCopy(t, r1)
	writeFile(t, r2, "b.txt", "from r2")
	if _, err := r2.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r1, "b.txt", "untracked")
	if _, err := r1.Pull(ctx, PullOptions{}); !errors.Is(err, ErrDirtyWorkTree) {
		t.Fatalf("Pull error = %v, want ErrDirtyWorkTree", err)
	}
	if got := readWorkFile(t, r1, "b.txt"); got != "untracked" {
		t.Errorf("b.txt = %q, want untracked", got)
	}
}

func TestPullAcceptsMatchingUntrackedFile(t *testing.T) {
	r1 := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r1, "a.txt", "v1")
	if _, err := r1.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	r2 := newSecondCopy(t, r1)
	writeFile(t, r2, "b.txt", "from r2")
	if _, err := r2.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r1, "b.txt", "from r2")
	if _, err := r1.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("Pull with matching untracked file: %v", err)
	}
	if got := readWorkFile(t, r1, "b.txt"); got != "from r2" {
		t.Errorf("b.txt = %q, want from r2", got)
	}
}

func TestPullPopulatesWorkTreeWithoutCheckout(t *testing.T) {
	r1 := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r1, "a.txt", "v1")
	writeFile(t, r1, "dir/b.txt", "beta")
	if _, err := r1.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	r2 := newSecondCopy(t, r1)
	result, err := r2.Pull(ctx, PullOptions{})
	if err != nil {
		t.Fatalf("Pull into fresh work tree: %v", err)
	}
	if result.UpToDate || result.CommitHash == "" {
		t.Fatalf("result = %+v, want a checkout", result)
	}
	if got := readWorkFile(t, r2, "a.txt"); got != "v1" {
		t.Errorf("a.txt = %q, want v1", got)
	}
	if got := readWorkFile(t, r2, "dir/b.txt"); got != "beta" {
		t.Errorf("dir/b.txt = %q, want beta", got)
	}
}

func TestPullWithoutCheckoutBlocksDifferingFile(t *testing.T) {
	r1 := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r1, "a.txt", "v1")
	if _, err := r1.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	r2 := newSecondCopy(t, r1)
	writeFile(t, r2, "a.txt", "local edit")
	if _, err := r2.Pull(ctx, PullOptions{}); !errors.Is(err, ErrDirtyWorkTree) {
		t.Fatalf("Pull error = %v, want ErrDirtyWorkTree", err)
	}
	if got := readWorkFile(t, r2, "a.txt"); got != "local edit" {
		t.Errorf("a.txt = %q, want local edit", got)
	}
}

func TestPullDryRunReportsChanges(t *testing.T) {
	r1 := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r1, "a.txt", "v1")
	writeFile(t, r1, "dir/b.txt", "beta")
	first, err := r1.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	r2 := newSecondCopy(t, r1)
	if _, err := r2.Pull(ctx, PullOptions{Force: true}); err != nil {
		t.Fatalf("populate second copy: %v", err)
	}
	writeFile(t, r2, "a.txt", "v2")
	if err := os.Remove(filepath.Join(r2.Worktree, "dir", "b.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r2, "c.txt", "three")
	second, err := r2.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	plan, err := r1.PullDryRun(ctx, false)
	if err != nil {
		t.Fatalf("PullDryRun: %v", err)
	}
	if plan.UpToDate || plan.Commits != 1 || plan.Files != 3 || plan.CommitHash != second {
		t.Fatalf("plan = %+v, want 1 commit and 3 files", plan)
	}
	if got := readWorkFile(t, r1, "a.txt"); got != "v1" {
		t.Errorf("a.txt = %q, want v1 after a dry run", got)
	}
	if got := readWorkFile(t, r1, "dir/b.txt"); got != "beta" {
		t.Errorf("dir/b.txt = %q, want beta after a dry run", got)
	}
	if _, err := os.Stat(filepath.Join(r1.Worktree, "c.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("c.txt appeared in the work tree after a dry run")
	}
	if got := checkoutState(t, r1); got != first {
		t.Errorf("checkout state = %s, want %s", got, first)
	}

	writeFile(t, r1, "a.txt", "local")
	dirty, err := r1.PullDryRun(ctx, false)
	if err != nil {
		t.Fatalf("dry run with local changes: %v", err)
	}
	if len(dirty.Conflicts) != 1 || dirty.Conflicts[0] != "a.txt" {
		t.Fatalf("conflicts = %v, want a.txt", dirty.Conflicts)
	}
	forced, err := r1.PullDryRun(ctx, true)
	if err != nil {
		t.Fatalf("forced dry run: %v", err)
	}
	if len(forced.Conflicts) != 0 {
		t.Errorf("forced conflicts = %v, want none", forced.Conflicts)
	}

	if _, err := r1.Pull(ctx, PullOptions{Force: true}); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	plan, err = r1.PullDryRun(ctx, false)
	if err != nil {
		t.Fatalf("PullDryRun after pull: %v", err)
	}
	if !plan.UpToDate || plan.CommitHash != second {
		t.Errorf("plan after pull = %+v, want up to date", plan)
	}
}

func TestSwitchUsesRecordedCheckout(t *testing.T) {
	r1 := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r1, "a.txt", "v1")
	first, err := r1.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := checkoutState(t, r1); got != first {
		t.Fatalf("checkout state = %s, want %s", got, first)
	}

	r2 := newSecondCopy(t, r1)
	writeFile(t, r2, "a.txt", "v2")
	second, err := r2.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// The branch head moved externally, but the work tree still matches the
	// recorded checkout, so switching is clean.
	if err := r1.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r1.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if got := readWorkFile(t, r1, "a.txt"); got != "v2" {
		t.Errorf("a.txt = %q, want v2", got)
	}
	if got := checkoutState(t, r1); got != second {
		t.Errorf("checkout state = %s, want %s", got, second)
	}
	if r1.Config.Branch != "alt" {
		t.Errorf("branch = %q, want alt", r1.Config.Branch)
	}
	expectChanges(t, status(t, r1), nil)
}

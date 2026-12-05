package repo

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/server"
)

type rebaseFixture struct {
	ctx  context.Context
	a    *Repo
	b    *Repo
	aDir string
	bDir string
}

// newRebaseFixture creates two server-mode worktrees with a shared first
// commit: a.txt = "base".
func newRebaseFixture(t *testing.T) *rebaseFixture {
	t.Helper()
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	f := &rebaseFixture{ctx: context.Background()}
	f.a, f.aDir = newServerWorktree(t, ts.URL, "demo", "")
	f.b, f.bDir = newServerWorktree(t, ts.URL, "demo", "")

	serverWriteFile(t, f.aDir, "a.txt", "base")
	if _, err := f.a.Commit(f.ctx, "base", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := f.a.Push(f.ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	if _, err := f.b.Pull(f.ctx, PullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}
	return f
}

// diverge makes A change a.txt and push, then B change a.txt locally.
func (f *rebaseFixture) diverge(t *testing.T, remote, local string) {
	t.Helper()
	serverWriteFile(t, f.aDir, "a.txt", remote)
	if _, err := f.a.Commit(f.ctx, "remote change", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := f.a.Push(f.ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	serverWriteFile(t, f.bDir, "a.txt", local)
	if _, err := f.b.Commit(f.ctx, "local change", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

func (f *rebaseFixture) assertClean(t *testing.T) {
	t.Helper()
	changes, err := f.b.Status(f.ctx, StatusOptions{})
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if len(changes) != 0 {
		t.Fatalf("status = %+v", changes)
	}
}

func TestRebaseReplaysDivergedCommits(t *testing.T) {
	f := newRebaseFixture(t)

	serverWriteFile(t, f.aDir, "a.txt", "remote")
	if _, err := f.a.Commit(f.ctx, "remote change", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := f.a.Push(f.ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	serverWriteFile(t, f.bDir, "b.txt", "local")
	if _, err := f.b.Commit(f.ctx, "local change", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}

	result, err := f.b.Rebase(f.ctx, RebaseOptions{})
	if err != nil {
		t.Fatalf("rebase: %v", err)
	}
	if result.Replayed != 1 {
		t.Fatalf("replayed = %d", result.Replayed)
	}
	if got := serverReadFile(t, f.bDir, "a.txt"); got != "remote" {
		t.Fatalf("a.txt = %q", got)
	}
	if got := serverReadFile(t, f.bDir, "b.txt"); got != "local" {
		t.Fatalf("b.txt = %q", got)
	}
	f.assertClean(t)

	// The replayed commit sits on the server head, so push is a fast-forward.
	upstream, err := upstreamHash(f.b)
	if err != nil {
		t.Fatal(err)
	}
	if result.CommitHash == upstream {
		t.Fatal("rebase did not create a new commit")
	}
	if _, err := f.b.Push(f.ctx); err != nil {
		t.Fatalf("push after rebase: %v", err)
	}
	if _, err := f.a.Pull(f.ctx, PullOptions{}); err != nil {
		t.Fatalf("pull after rebase: %v", err)
	}
	if got := serverReadFile(t, f.aDir, "b.txt"); got != "local" {
		t.Fatalf("a/b.txt = %q", got)
	}
}

func TestRebaseReportsProgress(t *testing.T) {
	f := newRebaseFixture(t)

	serverWriteFile(t, f.aDir, "a.txt", "remote")
	if _, err := f.a.Commit(f.ctx, "remote change", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := f.a.Push(f.ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	serverWriteFile(t, f.bDir, "b.txt", "one")
	if _, err := f.b.Commit(f.ctx, "local one", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	serverWriteFile(t, f.bDir, "c.txt", "two")
	if _, err := f.b.Commit(f.ctx, "local two", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}

	var events []RebaseProgress
	f.b.RebaseProgress = func(p RebaseProgress) { events = append(events, p) }

	result, err := f.b.Rebase(f.ctx, RebaseOptions{})
	if err != nil {
		t.Fatalf("rebase: %v", err)
	}
	if result.Replayed != 2 {
		t.Fatalf("replayed = %d", result.Replayed)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v, want one per replayed commit", events)
	}
	for i, p := range events {
		if p.Commits != i+1 || p.Total != 2 || p.Commit == "" {
			t.Errorf("event %d = %+v", i, p)
		}
	}
}

func TestRebaseConflictChoices(t *testing.T) {
	cases := []struct {
		name   string
		choice ConflictChoice
		check  func(t *testing.T, f *rebaseFixture)
	}{
		{"keep local", KeepLocal, func(t *testing.T, f *rebaseFixture) {
			if got := serverReadFile(t, f.bDir, "a.txt"); got != "local" {
				t.Fatalf("a.txt = %q", got)
			}
			if _, err := readIfExists(f.bDir, "a.remote.txt"); err == nil {
				t.Fatal("a.remote.txt should not exist")
			}
		}},
		{"take remote", TakeRemote, func(t *testing.T, f *rebaseFixture) {
			if got := serverReadFile(t, f.bDir, "a.txt"); got != "remote" {
				t.Fatalf("a.txt = %q", got)
			}
		}},
		{"keep both", KeepBoth, func(t *testing.T, f *rebaseFixture) {
			if got := serverReadFile(t, f.bDir, "a.txt"); got != "local" {
				t.Fatalf("a.txt = %q", got)
			}
			if got := serverReadFile(t, f.bDir, "a.remote.txt"); got != "remote" {
				t.Fatalf("a.remote.txt = %q", got)
			}
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newRebaseFixture(t)
			f.diverge(t, "remote", "local")

			result, err := f.b.Rebase(f.ctx, RebaseOptions{
				Resolve: func(Conflict) (ConflictChoice, error) { return tc.choice, nil },
			})
			if err != nil {
				t.Fatalf("rebase: %v", err)
			}
			if result.Replayed != 1 {
				t.Fatalf("replayed = %d", result.Replayed)
			}
			tc.check(t, f)
			f.assertClean(t)
		})
	}
}

func TestRebaseWithoutResolverStops(t *testing.T) {
	f := newRebaseFixture(t)
	f.diverge(t, "remote", "local")

	before, err := f.b.headHash(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.b.Rebase(f.ctx, RebaseOptions{})
	var conflictErr *RebaseConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("rebase error = %v", err)
	}
	if len(conflictErr.Paths) != 1 || conflictErr.Paths[0] != "a.txt" {
		t.Fatalf("conflict paths = %v", conflictErr.Paths)
	}

	after, err := f.b.headHash(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("branch moved from %s to %s", before, after)
	}

	// Aborting through the resolver has the same effect.
	_, err = f.b.Rebase(f.ctx, RebaseOptions{
		Resolve: func(Conflict) (ConflictChoice, error) { return 0, ErrRebaseAborted },
	})
	if !errors.Is(err, ErrRebaseAborted) {
		t.Fatalf("rebase error = %v", err)
	}
	after, err = f.b.headHash(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("branch moved from %s to %s", before, after)
	}
}

func TestAbortedRebaseDropsReplayCommits(t *testing.T) {
	f := newRebaseFixture(t)

	serverWriteFile(t, f.aDir, "a.txt", "remote")
	if _, err := f.a.Commit(f.ctx, "remote change", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := f.a.Push(f.ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	if _, err := f.b.Fetch(f.ctx); err != nil {
		t.Fatalf("fetch: %v", err)
	}

	serverWriteFile(t, f.bDir, "b.txt", "local")
	if _, err := f.b.Commit(f.ctx, "clean replay", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	serverWriteFile(t, f.bDir, "a.txt", "local")
	if _, err := f.b.Commit(f.ctx, "conflict", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}

	beforeCommits, err := db.ListCommitHashes(f.ctx, f.b.repoDB)
	if err != nil {
		t.Fatal(err)
	}
	beforeManifests, err := db.ListManifestHashes(f.ctx, f.b.repoDB)
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.b.Rebase(f.ctx, RebaseOptions{})
	var conflictErr *RebaseConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("rebase error = %v", err)
	}

	afterCommits, err := db.ListCommitHashes(f.ctx, f.b.repoDB)
	if err != nil {
		t.Fatal(err)
	}
	afterManifests, err := db.ListManifestHashes(f.ctx, f.b.repoDB)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterCommits) != len(beforeCommits) {
		t.Errorf("commits = %d after abort, want %d", len(afterCommits), len(beforeCommits))
	}
	if len(afterManifests) != len(beforeManifests) {
		t.Errorf("manifests = %d after abort, want %d", len(afterManifests), len(beforeManifests))
	}
}

func TestRebaseWhenBehind(t *testing.T) {
	f := newRebaseFixture(t)
	serverWriteFile(t, f.aDir, "a.txt", "remote")
	if _, err := f.a.Commit(f.ctx, "remote change", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := f.a.Push(f.ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	result, err := f.b.Rebase(f.ctx, RebaseOptions{})
	if err != nil {
		t.Fatalf("rebase: %v", err)
	}
	if !result.UpToDate {
		t.Fatalf("result = %+v", result)
	}
}

func upstreamHash(r *Repo) (string, error) {
	ref, err := db.GetUpstreamRef(context.Background(), r.repoDB, r.Config.Branch)
	if err != nil {
		return "", err
	}
	return ref.CommitHash, nil
}

func (r *Repo) headHash(ctx context.Context) (string, error) {
	ref, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if err != nil {
		return "", err
	}
	return ref.CommitHash, nil
}

func readIfExists(dir, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func TestRebaseDryRunReportsReplay(t *testing.T) {
	f := newRebaseFixture(t)
	serverWriteFile(t, f.aDir, "a.txt", "remote")
	if _, err := f.a.Commit(f.ctx, "remote change", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := f.a.Push(f.ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	serverWriteFile(t, f.bDir, "b.txt", "local")
	if _, err := f.b.Commit(f.ctx, "local change", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	before, err := f.b.headHash(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	plan, err := f.b.RebaseDryRun(f.ctx, false)
	if err != nil {
		t.Fatalf("RebaseDryRun: %v", err)
	}
	if plan.UpToDate || plan.Commits != 1 || plan.Files != 1 {
		t.Errorf("plan = %+v", plan)
	}
	if len(plan.Conflicts) != 0 || len(plan.Blocked) != 0 {
		t.Errorf("conflicts = %v, blocked = %v", plan.Conflicts, plan.Blocked)
	}
	after, err := f.b.headHash(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("dry run moved the branch from %s to %s", before, after)
	}
	if got := serverReadFile(t, f.bDir, "a.txt"); got != "base" {
		t.Errorf("dry run changed a.txt to %q", got)
	}
	if got := serverReadFile(t, f.bDir, "b.txt"); got != "local" {
		t.Errorf("dry run changed b.txt to %q", got)
	}

	if _, err := f.b.Rebase(f.ctx, RebaseOptions{}); err != nil {
		t.Fatalf("rebase: %v", err)
	}
	plan, err = f.b.RebaseDryRun(f.ctx, false)
	if err != nil {
		t.Fatalf("RebaseDryRun after rebase: %v", err)
	}
	if !plan.UpToDate {
		t.Errorf("plan after rebase = %+v", plan)
	}
}

func TestRebaseDryRunReportsConflictsAndBlockers(t *testing.T) {
	f := newRebaseFixture(t)
	f.diverge(t, "remote", "local")
	serverWriteFile(t, f.bDir, "a.txt", "dirty")

	plan, err := f.b.RebaseDryRun(f.ctx, false)
	if err != nil {
		t.Fatalf("RebaseDryRun: %v", err)
	}
	if want := []string{"a.txt"}; !reflect.DeepEqual(plan.Conflicts, want) {
		t.Errorf("conflicts = %v, want %v", plan.Conflicts, want)
	}
	if want := []string{"a.txt"}; !reflect.DeepEqual(plan.Blocked, want) {
		t.Errorf("blocked = %v, want %v", plan.Blocked, want)
	}

	forced, err := f.b.RebaseDryRun(f.ctx, true)
	if err != nil {
		t.Fatalf("forced RebaseDryRun: %v", err)
	}
	if len(forced.Blocked) != 0 {
		t.Errorf("forced blocked = %v", forced.Blocked)
	}
	if want := []string{"a.txt"}; !reflect.DeepEqual(forced.Conflicts, want) {
		t.Errorf("forced conflicts = %v, want %v", forced.Conflicts, want)
	}
	if got := serverReadFile(t, f.bDir, "a.txt"); got != "dirty" {
		t.Errorf("dry run changed a.txt to %q", got)
	}
}

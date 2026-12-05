package repo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
)

func journalState(t *testing.T, r *Repo, id string) (string, int) {
	t.Helper()
	var state string
	if err := r.meta.QueryRow(`SELECT state FROM checkouts WHERE id = ?`, id).Scan(&state); err != nil {
		t.Fatalf("read journal %s: %v", id, err)
	}
	var pending int
	if err := r.meta.QueryRow(`SELECT COUNT(*) FROM checkout_ops WHERE checkout_id = ? AND state != 'done'`, id).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	return state, pending
}

// interruptCheckout records a journal for switching to commit and applies only
// the first write, emulating a process that stopped mid-checkout.
func interruptCheckout(t *testing.T, r *Repo, commit string, entries []db.ManifestEntry, deletes []string) (id string, ops []db.CheckoutOp) {
	t.Helper()
	ctx := context.Background()

	id = newCheckoutID()
	now := time.Now().UnixNano()
	byPath := make(map[string]db.ManifestEntry, len(entries))
	for _, e := range entries {
		byPath[e.Path] = e
		seq := int64(len(ops))
		abs := r.absPath(e.Path)
		ops = append(ops, db.CheckoutOp{
			ID:          checkoutOpID(id, seq),
			CheckoutID:  id,
			Seq:         seq,
			Path:        e.Path,
			Action:      "write",
			FileHash:    e.FileHash,
			TempPath:    checkoutTempPath(abs, id, seq),
			State:       "pending",
			UpdatedAtNS: now,
		})
	}
	for _, path := range deletes {
		seq := int64(len(ops))
		ops = append(ops, db.CheckoutOp{
			ID:          checkoutOpID(id, seq),
			CheckoutID:  id,
			Seq:         seq,
			Path:        path,
			Action:      "delete",
			State:       "pending",
			UpdatedAtNS: now,
		})
	}
	rec := db.CheckoutRecord{ID: id, TargetCommit: commit, State: "running", StartedAtNS: now}
	if err := db.StartCheckout(ctx, r.meta, rec, ops); err != nil {
		t.Fatal(err)
	}

	first := ops[0]
	if err := r.materialize(ctx, byPath[first.Path], r.absPath(first.Path), first.TempPath, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.SetCheckoutOpState(ctx, r.meta, first.ID, "done", "", time.Now().UnixNano()); err != nil {
		t.Fatal(err)
	}
	if len(ops) > 1 {
		if err := db.SetCheckoutOpState(ctx, r.meta, ops[1].ID, "failed", "simulated failure", time.Now().UnixNano()); err != nil {
			t.Fatal(err)
		}
	}
	return id, ops
}

func TestSwitchResumesInterruptedCheckout(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "dir/b.txt", "beta")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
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
	altHead, err := r.Commit(ctx, "alt work", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatal(err)
	}

	target, err := r.commitEntries(ctx, altHead)
	if err != nil {
		t.Fatal(err)
	}
	entries := []db.ManifestEntry{target["a.txt"], target["c.txt"]}
	id, _ := interruptCheckout(t, r, altHead, entries, []string{"dir/b.txt"})
	if _, err := os.Stat(r.absPath("c.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("c.txt should not exist before resume: %v", err)
	}

	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatalf("Switch resume: %v", err)
	}

	if got := readWorkFile(t, r, "a.txt"); got != "alt-alpha" {
		t.Errorf("a.txt = %q", got)
	}
	if got := readWorkFile(t, r, "c.txt"); got != "gamma" {
		t.Errorf("c.txt = %q", got)
	}
	if _, err := os.Stat(r.absPath("dir/b.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dir/b.txt still present")
	}
	if r.Config.Branch != "alt" {
		t.Errorf("branch = %q", r.Config.Branch)
	}

	state, pending := journalState(t, r, id)
	if state != "done" || pending != 0 {
		t.Errorf("journal = %s with %d pending ops", state, pending)
	}
	if _, err := db.LatestOpenCheckout(ctx, r.meta); !errors.Is(err, db.ErrNotFound) {
		t.Errorf("journal still open: %v", err)
	}

	recorded, err := db.GetCheckoutState(ctx, r.meta)
	if err != nil {
		t.Fatal(err)
	}
	if recorded.CommitHash != altHead {
		t.Errorf("checkout state = %s, want %s", recorded.CommitHash, altHead)
	}

	saved, err := config.Load(filepath.Join(r.Worktree, ".tome", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Branch != "alt" {
		t.Errorf("saved branch = %q", saved.Branch)
	}

	if changes, err := r.Status(ctx, StatusOptions{}); err != nil {
		t.Fatal(err)
	} else if len(changes) != 0 {
		t.Errorf("status after resume = %+v", changes)
	}
}

func TestResumeRunsPlannedDeletes(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "keep.txt", "k")
	writeFile(t, r, "old.txt", "o")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	// An interrupted checkout that had planned a delete but not run it.
	id := newCheckoutID()
	now := time.Now().UnixNano()
	op := db.CheckoutOp{
		ID: checkoutOpID(id, 0), CheckoutID: id, Seq: 0,
		Path: "old.txt", Action: "delete", State: "pending", UpdatedAtNS: now,
	}
	ref, err := db.GetRef(ctx, r.repoDB, BranchMain)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.StartCheckout(ctx, r.meta, db.CheckoutRecord{
		ID: id, TargetCommit: ref.CommitHash, State: "running", StartedAtNS: now,
	}, []db.CheckoutOp{op}); err != nil {
		t.Fatal(err)
	}

	if _, err := r.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("Pull resume: %v", err)
	}
	if _, err := os.Stat(r.absPath("old.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old.txt still present")
	}
	if state, pending := journalState(t, r, id); state != "done" || pending != 0 {
		t.Errorf("journal = %s with %d pending ops", state, pending)
	}
}

func TestResumeAbortsMissingTarget(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	id := newCheckoutID()
	if err := db.StartCheckout(ctx, r.meta, db.CheckoutRecord{
		ID: id, TargetCommit: "deadbeef", State: "running", StartedAtNS: time.Now().UnixNano(),
	}, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := r.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if state, _ := journalState(t, r, id); state != "aborted" {
		t.Errorf("journal = %s, want aborted", state)
	}
	if _, err := db.LatestOpenCheckout(ctx, r.meta); !errors.Is(err, db.ErrNotFound) {
		t.Errorf("aborted journal still open: %v", err)
	}
}

func TestCommitRefusesIncompleteCheckout(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := db.StartCheckout(ctx, r.meta, db.CheckoutRecord{
		ID: newCheckoutID(), TargetCommit: "deadbeef", State: "running",
		StartedAtNS: time.Now().UnixNano(),
	}, nil); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r, "b.txt", "beta")
	if _, err := r.Commit(ctx, "second", CommitOptions{}); err == nil {
		t.Fatal("expected commit to refuse while a checkout is incomplete")
	}
}

func TestGCRefusesOpenCheckout(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := db.StartCheckout(ctx, r.meta, db.CheckoutRecord{
		ID: newCheckoutID(), TargetCommit: "deadbeef", State: "running",
		StartedAtNS: time.Now().UnixNano(),
	}, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := r.GC(ctx, GCOptions{}); err == nil {
		t.Fatal("expected gc to refuse while a checkout is open")
	}
}

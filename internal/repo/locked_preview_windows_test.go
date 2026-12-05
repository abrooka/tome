//go:build windows

package repo

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPullDryRunReportsLockedFiles(t *testing.T) {
	r1 := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r1, "a.txt", "v1")
	if _, err := r1.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	r2 := newSecondCopy(t, r1)
	if _, err := r2.Pull(ctx, PullOptions{Force: true}); err != nil {
		t.Fatalf("populate second copy: %v", err)
	}
	writeFile(t, r2, "a.txt", "v2")
	if _, err := r2.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	unlock := lockFile(t, filepath.Join(r1.Worktree, "a.txt"))
	defer unlock()

	plan, err := r1.PullDryRun(ctx, false)
	if err != nil {
		t.Fatalf("PullDryRun: %v", err)
	}
	if plan.Files != 1 || len(plan.Conflicts) != 0 {
		t.Errorf("plan = %+v", plan)
	}
	if want := []string{"a.txt"}; !reflect.DeepEqual(plan.Locked, want) {
		t.Errorf("locked = %v, want %v", plan.Locked, want)
	}
	if got := readWorkFile(t, r1, "a.txt"); got != "v1" {
		t.Errorf("dry run changed a.txt to %q", got)
	}
}

func TestSwitchDryRunReportsLockedFiles(t *testing.T) {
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

	unlock := lockFile(t, filepath.Join(r.Worktree, "a.txt"))
	defer unlock()

	plan, err := r.SwitchDryRun(ctx, "alt", false)
	if err != nil {
		t.Fatalf("SwitchDryRun: %v", err)
	}
	if plan.Files != 1 || len(plan.Conflicts) != 0 {
		t.Errorf("plan = %+v", plan)
	}
	if want := []string{"a.txt"}; !reflect.DeepEqual(plan.Locked, want) {
		t.Errorf("locked = %v, want %v", plan.Locked, want)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "v1" {
		t.Errorf("dry run changed a.txt to %q", got)
	}
}

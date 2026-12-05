package repo

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
)

// Branches lists all branch refs ordered by name.
func (r *Repo) Branches(ctx context.Context) ([]db.Ref, error) {
	return db.ListRefs(ctx, r.repoDB)
}

// CreateBranch points a new branch at the current HEAD.
func (r *Repo) CreateBranch(ctx context.Context, name string) error {
	head, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		return errors.New("no commits yet")
	}
	if err != nil {
		return err
	}
	return r.CreateBranchAt(ctx, name, head.CommitHash)
}

// CreateBranchAt points a new branch at commit.
func (r *Repo) CreateBranchAt(ctx context.Context, name, commit string) error {
	if !config.ValidBranchName(name) {
		return fmt.Errorf("invalid branch name %q", name)
	}

	if _, err := db.GetCommit(ctx, r.repoDB, commit); errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("commit %q does not exist", commit)
	} else if err != nil {
		return err
	}

	if _, err := db.GetRef(ctx, r.repoDB, name); err == nil {
		return fmt.Errorf("branch %q already exists", name)
	} else if !errors.Is(err, db.ErrNotFound) {
		return err
	}

	return db.CreateRef(ctx, r.repoDB, name, commit, time.Now().UnixNano(), r.Config.Author.Name)
}

// DeleteBranch removes a branch ref. The current branch cannot be deleted, and
// unless force is set the head must be reachable from another local ref or the
// branch's fetched upstream, so deleting the ref cannot orphan commits.
func (r *Repo) DeleteBranch(ctx context.Context, name string, force bool) error {
	if name == r.Config.Branch {
		return fmt.Errorf("cannot delete the current branch %q; switch first", name)
	}
	ref, err := db.GetRef(ctx, r.repoDB, name)
	if errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("branch %q does not exist", name)
	}
	if err != nil {
		return err
	}
	if !force {
		safe, err := r.branchKeptElsewhere(ctx, name, ref.CommitHash)
		if err != nil {
			return err
		}
		if !safe {
			return fmt.Errorf("branch %q has commits no other branch reaches; use --force to delete it", name)
		}
	}
	return db.DeleteRef(ctx, r.repoDB, name)
}

// BranchDeletePlan reports whether a branch can be deleted without force.
type BranchDeletePlan struct {
	Branch     string
	Blocked    bool
	CommitHash string
}

// BranchDeleteDryRun reports whether DeleteBranch would refuse name for
// orphaning commits. It writes nothing.
func (r *Repo) BranchDeleteDryRun(ctx context.Context, name string) (BranchDeletePlan, error) {
	if name == r.Config.Branch {
		return BranchDeletePlan{}, fmt.Errorf("cannot delete the current branch %q; switch first", name)
	}
	ref, err := db.GetRef(ctx, r.repoDB, name)
	if errors.Is(err, db.ErrNotFound) {
		return BranchDeletePlan{}, fmt.Errorf("branch %q does not exist", name)
	}
	if err != nil {
		return BranchDeletePlan{}, err
	}
	safe, err := r.branchKeptElsewhere(ctx, name, ref.CommitHash)
	if err != nil {
		return BranchDeletePlan{}, err
	}
	return BranchDeletePlan{Branch: name, Blocked: !safe, CommitHash: ref.CommitHash}, nil
}

// branchKeptElsewhere reports whether commit is reachable from another local
// ref or from the branch's fetched upstream.
func (r *Repo) branchKeptElsewhere(ctx context.Context, name, commit string) (bool, error) {
	refs, err := db.ListRefs(ctx, r.repoDB)
	if err != nil {
		return false, err
	}
	for _, ref := range refs {
		if ref.Name == name {
			continue
		}
		ok, err := r.isAncestor(ctx, commit, ref.CommitHash)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	upstream, err := db.GetUpstreamRef(ctx, r.repoDB, name)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return r.isAncestor(ctx, commit, upstream.CommitHash)
}

// RenameBranch renames a branch ref. When the current branch is renamed, the
// persisted branch setting follows it.
func (r *Repo) RenameBranch(ctx context.Context, oldName, newName string) error {
	if !config.ValidBranchName(newName) {
		return fmt.Errorf("invalid branch name %q", newName)
	}
	if oldName == newName {
		return fmt.Errorf("new branch name %q is the same as the old name", newName)
	}
	if _, err := db.GetRef(ctx, r.repoDB, newName); err == nil {
		return fmt.Errorf("branch %q already exists", newName)
	} else if !errors.Is(err, db.ErrNotFound) {
		return err
	}

	if err := db.RenameRef(ctx, r.repoDB, oldName, newName); errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("branch %q does not exist", oldName)
	} else if err != nil {
		return err
	}

	changed := false
	if oldName == r.Config.Branch {
		r.Config.Branch = newName
		changed = true
	}
	if oldName == r.Config.PreviousBranch {
		r.Config.PreviousBranch = newName
		changed = true
	}
	if changed {
		return config.Save(filepath.Join(r.Worktree, ".tome", "config.toml"), r.Config)
	}
	return nil
}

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
	if !config.ValidBranchName(name) {
		return fmt.Errorf("invalid branch name %q", name)
	}

	head, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		return errors.New("no commits yet")
	}
	if err != nil {
		return err
	}

	if _, err := db.GetRef(ctx, r.repoDB, name); err == nil {
		return fmt.Errorf("branch %q already exists", name)
	} else if !errors.Is(err, db.ErrNotFound) {
		return err
	}

	return db.CreateRef(ctx, r.repoDB, name, head.CommitHash, time.Now().UnixNano(), r.Config.Author.Name)
}

// DeleteBranch removes a branch ref. The current branch cannot be deleted.
func (r *Repo) DeleteBranch(ctx context.Context, name string) error {
	if name == r.Config.Branch {
		return fmt.Errorf("cannot delete the current branch %q; switch first", name)
	}
	if err := db.DeleteRef(ctx, r.repoDB, name); errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("branch %q does not exist", name)
	} else if err != nil {
		return err
	}
	return nil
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

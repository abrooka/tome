package repo

import (
	"context"
	"errors"
	"fmt"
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

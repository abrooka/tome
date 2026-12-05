package repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/abrooka/tome/internal/db"
)

// Log returns commits from the branch head backwards, newest first. A limit of
// zero or less returns the whole chain.
func (r *Repo) Log(ctx context.Context, limit int) ([]db.CommitRecord, error) {
	ref, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.logFrom(ctx, ref.CommitHash, limit)
}

// LogAt returns the commits reachable from ref, a branch name or commit hash
// prefix, newest first. In server mode a ref missing locally is fetched first.
func (r *Repo) LogAt(ctx context.Context, ref string, limit int) ([]db.CommitRecord, error) {
	hash, err := r.resolveCommitForRead(ctx, ref)
	if err != nil {
		return nil, err
	}
	return r.logFrom(ctx, hash, limit)
}

func (r *Repo) logFrom(ctx context.Context, hash string, limit int) ([]db.CommitRecord, error) {
	var commits []db.CommitRecord
	seen := make(map[string]bool)
	for hash != "" && (limit <= 0 || len(commits) < limit) {
		if seen[hash] {
			return nil, fmt.Errorf("commit chain contains a cycle at %s", hash)
		}
		seen[hash] = true

		commit, err := db.GetCommit(ctx, r.repoDB, hash)
		if errors.Is(err, db.ErrNotFound) {
			return nil, fmt.Errorf("missing commit %s", hash)
		}
		if err != nil {
			return nil, err
		}
		commits = append(commits, commit)
		hash = commit.ParentHash
	}
	return commits, nil
}

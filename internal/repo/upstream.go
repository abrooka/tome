package repo

import (
	"context"
	"errors"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
)

// UpstreamStatus relates the current branch to the last fetched upstream head.
type UpstreamStatus struct {
	Branch string
	Ahead  int
	Behind int
}

// UpstreamStatus compares the current branch with its upstream ref. ok is
// false outside server mode or when either ref is missing.
func (r *Repo) UpstreamStatus(ctx context.Context) (UpstreamStatus, bool, error) {
	if r.Config.Mode != config.ModeServer {
		return UpstreamStatus{}, false, nil
	}
	local, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		return UpstreamStatus{}, false, nil
	}
	if err != nil {
		return UpstreamStatus{}, false, err
	}
	upstream, err := db.GetUpstreamRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		return UpstreamStatus{}, false, nil
	}
	if err != nil {
		return UpstreamStatus{}, false, err
	}

	status := UpstreamStatus{Branch: r.Config.Branch}
	if local.CommitHash == upstream.CommitHash {
		return status, true, nil
	}

	positions := make(map[string]int)
	walked := 0
	for hash := local.CommitHash; hash != ""; walked++ {
		positions[hash] = walked
		commit, err := db.GetCommit(ctx, r.repoDB, hash)
		if errors.Is(err, db.ErrNotFound) {
			break
		}
		if err != nil {
			return UpstreamStatus{}, false, err
		}
		hash = commit.ParentHash
	}

	status.Ahead = walked
	behind := 0
	for hash := upstream.CommitHash; hash != ""; behind++ {
		if pos, found := positions[hash]; found {
			status.Ahead = pos
			status.Behind = behind
			return status, true, nil
		}
		commit, err := db.GetCommit(ctx, r.repoDB, hash)
		if errors.Is(err, db.ErrNotFound) {
			break
		}
		if err != nil {
			return UpstreamStatus{}, false, err
		}
		hash = commit.ParentHash
	}
	status.Behind = behind
	return status, true, nil
}

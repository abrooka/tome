package repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/abrooka/tome/internal/db"
)

type PullOptions struct {
	Force bool
}

type PullResult struct {
	UpToDate   bool
	CommitHash string
}

// Pull fast-forwards the work tree to the current branch head.
func (r *Repo) Pull(ctx context.Context, opts PullOptions) (PullResult, error) {
	if err := r.resumeCheckout(ctx); err != nil {
		return PullResult{}, err
	}

	ref, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		return PullResult{UpToDate: true}, nil
	}
	if err != nil {
		return PullResult{}, err
	}

	baseline, hasBaseline, err := r.checkoutBaseline(ctx)
	if err != nil {
		return PullResult{}, err
	}

	var current map[string]db.ManifestEntry
	if hasBaseline {
		if baseline == ref.CommitHash {
			return PullResult{UpToDate: true, CommitHash: baseline}, nil
		}
		current, err = r.commitEntries(ctx, baseline)
	} else {
		current, err = r.headEntries(ctx)
	}
	if err != nil {
		return PullResult{}, err
	}

	if !opts.Force {
		if err := r.ensureCleanWorkTree(ctx, current); err != nil {
			return PullResult{}, err
		}
	}

	commit, err := db.GetCommit(ctx, r.repoDB, ref.CommitHash)
	if errors.Is(err, db.ErrNotFound) {
		return PullResult{}, fmt.Errorf("branch %q points to missing commit %s", r.Config.Branch, ref.CommitHash)
	}
	if err != nil {
		return PullResult{}, err
	}
	target, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return PullResult{}, err
	}

	if err := r.checkout(ctx, ref.CommitHash, current, target); err != nil {
		return PullResult{}, err
	}
	if err := r.recordCheckout(ctx, ref.CommitHash); err != nil {
		return PullResult{}, err
	}
	return PullResult{CommitHash: ref.CommitHash}, nil
}

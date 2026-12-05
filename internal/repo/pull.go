package repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/abrooka/tome/internal/config"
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

	local, hasLocal := db.Ref{}, false
	localRef, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if err == nil {
		local, hasLocal = localRef, true
	} else if !errors.Is(err, db.ErrNotFound) {
		return PullResult{}, err
	}

	if r.Config.Mode == config.ModeServer {
		fetched, err := r.Fetch(ctx)
		if errors.Is(err, ErrRemoteBranchMissing) {
			if hasLocal {
				return PullResult{UpToDate: true, CommitHash: local.CommitHash}, nil
			}
			return PullResult{}, fmt.Errorf("the server has no branch %q; push first", r.Config.Branch)
		}
		if err != nil {
			return PullResult{}, err
		}
		if hasLocal && local.CommitHash != fetched.CommitHash {
			ok, err := r.isAncestor(ctx, local.CommitHash, fetched.CommitHash)
			if err != nil {
				return PullResult{}, err
			}
			if !ok {
				return PullResult{}, fmt.Errorf(
					"local branch %q has commits the server does not; run tome push or rebase", r.Config.Branch)
			}
			if err := r.setLocalRef(ctx, fetched.CommitHash); err != nil {
				return PullResult{}, err
			}
		}
		if !hasLocal {
			if err := r.setLocalRef(ctx, fetched.CommitHash); err != nil {
				return PullResult{}, err
			}
		}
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
	switch {
	case hasBaseline && baseline == ref.CommitHash:
		return PullResult{UpToDate: true, CommitHash: baseline}, nil
	case hasBaseline:
		current, err = r.commitEntries(ctx, baseline)
	case hasLocal:
		current, err = r.headEntries(ctx)
	default:
		current = map[string]db.ManifestEntry{}
	}
	if err != nil {
		return PullResult{}, err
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

	// Without a recorded checkout the work tree was never reconciled with a
	// commit. Compare it against an empty baseline so an empty or already
	// matching tree fast-forwards; checkout still uses the work index.
	guardBase := current
	if !hasBaseline {
		guardBase = map[string]db.ManifestEntry{}
	}
	if !opts.Force {
		if err := r.ensureCleanWorkTree(ctx, guardBase, entryMap(target)); err != nil {
			return PullResult{}, err
		}
	}

	if err := r.checkout(ctx, ref.CommitHash, current, target); err != nil {
		return PullResult{}, err
	}
	if err := r.recordCheckout(ctx, ref.CommitHash); err != nil {
		return PullResult{}, err
	}
	return PullResult{CommitHash: ref.CommitHash}, nil
}

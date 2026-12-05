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

// PullPlan reports what a pull would fast-forward and change.
type PullPlan struct {
	UpToDate   bool
	Commits    int
	Files      int
	Conflicts  []string
	CommitHash string
}

// PullDryRun reports the commits a pull would fast-forward, the files it would
// change and the local paths that would block it without moving the branch ref
// or touching the work tree. In server mode it fetches the branch first, like
// a real pull.
func (r *Repo) PullDryRun(ctx context.Context, force bool) (PullPlan, error) {
	local, hasLocal := db.Ref{}, false
	localRef, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if err == nil {
		local, hasLocal = localRef, true
	} else if !errors.Is(err, db.ErrNotFound) {
		return PullPlan{}, err
	}

	target := local.CommitHash
	if r.Config.Mode == config.ModeServer {
		fetched, err := r.Fetch(ctx)
		if errors.Is(err, ErrRemoteBranchMissing) {
			if hasLocal {
				return PullPlan{UpToDate: true, CommitHash: local.CommitHash}, nil
			}
			return PullPlan{}, fmt.Errorf("the server has no branch %q; push first", r.Config.Branch)
		}
		if err != nil {
			return PullPlan{}, err
		}
		target = fetched.CommitHash
		if hasLocal && target != local.CommitHash {
			ok, err := r.isAncestor(ctx, local.CommitHash, target)
			if err != nil {
				return PullPlan{}, err
			}
			if !ok {
				return PullPlan{}, fmt.Errorf(
					"local branch %q has commits the server does not; run tome push or rebase", r.Config.Branch)
			}
		}
	} else if !hasLocal {
		return PullPlan{UpToDate: true}, nil
	}

	baseline, hasBaseline, err := r.checkoutBaseline(ctx)
	if err != nil {
		return PullPlan{}, err
	}
	if hasBaseline && baseline == target {
		return PullPlan{UpToDate: true, CommitHash: baseline}, nil
	}

	var current map[string]db.ManifestEntry
	switch {
	case hasBaseline:
		current, err = r.commitEntries(ctx, baseline)
	case hasLocal:
		current, err = r.headEntries(ctx)
	default:
		current = map[string]db.ManifestEntry{}
	}
	if err != nil {
		return PullPlan{}, err
	}

	commit, err := db.GetCommit(ctx, r.repoDB, target)
	if err != nil {
		return PullPlan{}, err
	}
	targetEntries, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return PullPlan{}, err
	}

	guardBase := current
	if !hasBaseline {
		guardBase = map[string]db.ManifestEntry{}
	}
	var conflicts []string
	if !force {
		conflicts, err = r.blockedPaths(ctx, guardBase, entryMap(targetEntries))
		if err != nil {
			return PullPlan{}, err
		}
	}

	commits, err := r.planCommits(ctx, target, baseline, hasBaseline, local.CommitHash, hasLocal)
	if err != nil {
		return PullPlan{}, err
	}
	return PullPlan{
		Commits:    commits,
		Files:      countManifestChanges(current, targetEntries),
		Conflicts:  conflicts,
		CommitHash: target,
	}, nil
}

// planCommits counts the commits a pull would apply to the work tree. The base
// is the recorded checkout, falling back to the local head and then to the
// root. A baseline from an unrelated history cannot bound the chain, so the
// preview counts everything behind the target instead.
func (r *Repo) planCommits(ctx context.Context, target, baseline string, hasBaseline bool, local string, hasLocal bool) (int, error) {
	base := ""
	switch {
	case hasBaseline:
		base = baseline
	case hasLocal:
		base = local
	}
	chain, err := r.localChain(ctx, target, base)
	if err != nil && base != "" {
		chain, err = r.localChain(ctx, target, "")
	}
	if err != nil {
		return 0, err
	}
	return len(chain), nil
}

// countManifestChanges counts paths added, modified or deleted between two
// manifests, ignoring mtimes.
func countManifestChanges(current map[string]db.ManifestEntry, target []db.ManifestEntry) int {
	changes := 0
	seen := make(map[string]bool, len(target))
	for _, want := range target {
		seen[want.Path] = true
		have, ok := current[want.Path]
		if !ok || have.FileHash != want.FileHash || have.Mode != want.Mode {
			changes++
		}
	}
	for path := range current {
		if !seen[path] {
			changes++
		}
	}
	return changes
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

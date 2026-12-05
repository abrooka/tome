package repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/storage"
)

type GCOptions struct {
	DryRun bool
	// Grace keeps objects modified less than this long ago, so a concurrent
	// commit that has uploaded objects but not yet written its ref is safe.
	// Zero disables the guard.
	Grace time.Duration
}

type GCResult struct {
	DryRun       bool
	Objects      int
	ObjectBytes  int64
	CacheObjects int
	Commits      int
	Manifests    int
	Files        int
}

// GC removes objects and metadata unreachable from any branch.
func (r *Repo) GC(ctx context.Context, opts GCOptions) (GCResult, error) {
	result := GCResult{DryRun: opts.DryRun}

	if r.Config.Mode == config.ModeServer {
		return result, errors.New("gc runs on the server in server mode")
	}

	if _, err := db.LatestOpenCheckout(ctx, r.meta); err == nil {
		return result, errors.New("a checkout is in progress; resume it before gc")
	} else if !errors.Is(err, db.ErrNotFound) {
		return result, err
	}

	refs, err := db.ListRefs(ctx, r.repoDB)
	if err != nil {
		return result, err
	}

	reachableCommits := make(map[string]bool)
	reachableManifests := make(map[string]bool)
	reachableFiles := make(map[string]bool)
	reachableObjects := make(map[string]bool)

	for _, ref := range refs {
		hash := ref.CommitHash
		for hash != "" && !reachableCommits[hash] {
			reachableCommits[hash] = true
			commit, err := db.GetCommit(ctx, r.repoDB, hash)
			if errors.Is(err, db.ErrNotFound) {
				return result, fmt.Errorf("branch %s points to missing commit %s", ref.Name, hash)
			}
			if err != nil {
				return result, err
			}
			reachableManifests[commit.ManifestHash] = true

			entries, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
			if err != nil {
				return result, err
			}
			for _, e := range entries {
				reachableFiles[e.FileHash] = true
				reachableObjects[objectKey(e.FileHash)] = true
			}
			hash = commit.ParentHash
		}
	}

	for fileHash := range reachableFiles {
		record, err := db.GetFile(ctx, r.repoDB, fileHash)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return result, err
		}
		for _, c := range record.Chunks {
			reachableObjects[objectKey(c.Hash)] = true
		}
	}

	prune, err := r.unreachableMetadata(ctx, reachableCommits, reachableManifests, reachableFiles)
	if err != nil {
		return result, err
	}
	result.Commits = len(prune.Commits)
	result.Manifests = len(prune.Manifests)
	result.Files = len(prune.Files)

	garbage, bytes, err := r.unreachableObjects(ctx, reachableObjects, time.Now().Add(-opts.Grace))
	if err != nil {
		return result, err
	}
	result.Objects = len(garbage)
	result.ObjectBytes = bytes

	cached, err := r.pruneObjectCache(reachableObjects, opts.DryRun)
	if err != nil {
		return result, err
	}
	result.CacheObjects = cached

	if opts.DryRun {
		return result, nil
	}

	if err := db.PruneMetadata(ctx, r.repoDB, prune); err != nil {
		return result, err
	}
	for _, obj := range garbage {
		if err := r.store.Delete(ctx, obj.Key); err != nil {
			return result, fmt.Errorf("delete %s: %w", obj.Key, err)
		}
	}
	return result, nil
}

func (r *Repo) unreachableMetadata(ctx context.Context,
	commits, manifests, files map[string]bool,
) (db.PruneSet, error) {
	var prune db.PruneSet

	allCommits, err := db.ListCommitHashes(ctx, r.repoDB)
	if err != nil {
		return prune, err
	}
	for _, hash := range allCommits {
		if !commits[hash] {
			prune.Commits = append(prune.Commits, hash)
		}
	}

	allManifests, err := db.ListManifestHashes(ctx, r.repoDB)
	if err != nil {
		return prune, err
	}
	for _, hash := range allManifests {
		if !manifests[hash] {
			prune.Manifests = append(prune.Manifests, hash)
		}
	}

	allFiles, err := db.ListFileHashes(ctx, r.repoDB)
	if err != nil {
		return prune, err
	}
	for _, hash := range allFiles {
		if !files[hash] {
			prune.Files = append(prune.Files, hash)
		}
	}
	return prune, nil
}

func (r *Repo) unreachableObjects(ctx context.Context, reachable map[string]bool, cutoff time.Time) ([]storage.ObjectInfo, int64, error) {
	objects, err := r.store.List(ctx, "objects/")
	if err != nil {
		return nil, 0, err
	}
	var garbage []storage.ObjectInfo
	var bytes int64
	for _, obj := range objects {
		if reachable[obj.Key] {
			continue
		}
		if !obj.ModTime.IsZero() && obj.ModTime.After(cutoff) {
			continue
		}
		garbage = append(garbage, obj)
		bytes += obj.Size
	}
	return garbage, bytes, nil
}

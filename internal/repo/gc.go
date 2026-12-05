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
	// CacheMaxBytes bounds the local object cache: entries no ref reaches are
	// evicted oldest first until the cache is at most this many bytes. Zero
	// removes every unreferenced cached entry.
	CacheMaxBytes int64
}

type GCResult struct {
	DryRun              bool
	Objects             int
	ObjectBytes         int64
	CacheObjects        int
	CacheBytes          int64
	CacheRemaining      int
	CacheRemainingBytes int64
	Commits             int
	Manifests           int
	Files               int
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

	reachable, err := r.reachableSets(ctx)
	if err != nil {
		return result, err
	}

	prune, err := r.unreachableMetadata(ctx, reachable.commits, reachable.manifests, reachable.files)
	if err != nil {
		return result, err
	}
	result.Commits = len(prune.Commits)
	result.Manifests = len(prune.Manifests)
	result.Files = len(prune.Files)

	garbage, bytes, err := r.unreachableObjects(ctx, reachable.objects, time.Now().Add(-opts.Grace))
	if err != nil {
		return result, err
	}
	result.Objects = len(garbage)
	result.ObjectBytes = bytes

	cacheTrim, err := r.trimObjectCache(reachable.objects, opts.CacheMaxBytes, opts.DryRun, r.GCProgress)
	if err != nil {
		return result, err
	}
	result.CacheObjects = cacheTrim.Removed
	result.CacheBytes = cacheTrim.RemovedBytes
	result.CacheRemaining = cacheTrim.Remaining
	result.CacheRemainingBytes = cacheTrim.RemainingBytes

	if opts.DryRun {
		return result, nil
	}

	tracker := newGCTracker(r.GCProgress, len(garbage))
	if err := db.PruneMetadata(ctx, r.repoDB, prune); err != nil {
		return result, err
	}
	tracker.metadata(len(prune.Commits), len(prune.Manifests), len(prune.Files))
	for _, obj := range garbage {
		if err := r.store.Delete(ctx, obj.Key); err != nil {
			return result, fmt.Errorf("delete %s: %w", obj.Key, err)
		}
		tracker.deleted(obj.Size)
	}
	return result, nil
}

// reachableSets walks every branch ref and records the commits, manifests,
// files and objects they reach.
type reachableSets struct {
	commits   map[string]bool
	manifests map[string]bool
	files     map[string]bool
	objects   map[string]bool
}

func (r *Repo) reachableSets(ctx context.Context) (reachableSets, error) {
	set := reachableSets{
		commits:   make(map[string]bool),
		manifests: make(map[string]bool),
		files:     make(map[string]bool),
		objects:   make(map[string]bool),
	}

	refs, err := db.ListRefs(ctx, r.repoDB)
	if err != nil {
		return set, err
	}

	for _, ref := range refs {
		hash := ref.CommitHash
		for hash != "" && !set.commits[hash] {
			set.commits[hash] = true
			commit, err := db.GetCommit(ctx, r.repoDB, hash)
			if errors.Is(err, db.ErrNotFound) {
				return set, fmt.Errorf("branch %s points to missing commit %s", ref.Name, hash)
			}
			if err != nil {
				return set, err
			}
			set.manifests[commit.ManifestHash] = true

			entries, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
			if err != nil {
				return set, err
			}
			for _, e := range entries {
				set.files[e.FileHash] = true
				set.objects[objectKey(e.FileHash)] = true
			}
			hash = commit.ParentHash
		}
	}

	for fileHash := range set.files {
		record, err := db.GetFile(ctx, r.repoDB, fileHash)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return set, err
		}
		for _, c := range record.Chunks {
			set.objects[objectKey(c.Hash)] = true
		}
	}
	return set, nil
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

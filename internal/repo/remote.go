package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/remote"
	"github.com/abrooka/tome/internal/version"
	"github.com/abrooka/tome/internal/wire"
)

// ErrRemoteBranchMissing is returned when the server has no such branch.
var ErrRemoteBranchMissing = errors.New("remote branch does not exist")

type FetchResult struct {
	UpToDate   bool
	CommitHash string
}

// Fetch downloads commit metadata for the current branch without touching the
// work tree or the local branch. It updates the upstream ref.
func (r *Repo) Fetch(ctx context.Context) (FetchResult, error) {
	return r.fetchBranch(ctx, r.Config.Branch)
}

// fetchBranch downloads commit metadata for branch without touching the work
// tree or any local branch. It updates that branch's upstream ref.
func (r *Repo) fetchBranch(ctx context.Context, branch string) (FetchResult, error) {
	if err := r.requireServerMode("fetch"); err != nil {
		return FetchResult{}, err
	}
	if err := r.checkServerFormat(ctx); err != nil {
		return FetchResult{}, err
	}

	client := r.remoteClient()
	ref, err := client.GetRef(ctx, branch)
	if errors.Is(err, remote.ErrRefNotFound) {
		return FetchResult{}, fmt.Errorf("%w: %s", ErrRemoteBranchMissing, branch)
	}
	if err != nil {
		return FetchResult{}, err
	}

	hash := ref.Commit
	fetched := 0
	for {
		if _, err := db.GetCommit(ctx, r.repoDB, hash); err == nil {
			break
		} else if !errors.Is(err, db.ErrNotFound) {
			return FetchResult{}, err
		}

		bundle, err := client.GetCommit(ctx, hash)
		if remote.StatusCode(err) == 404 {
			return FetchResult{}, fmt.Errorf("commit %s is missing on the server", hash)
		}
		if err != nil {
			return FetchResult{}, err
		}
		metadata, err := bundle.Metadata()
		if err != nil {
			return FetchResult{}, fmt.Errorf("commit %s: %w", hash, err)
		}
		if metadata.CommitHash != hash {
			return FetchResult{}, fmt.Errorf("server returned commit %s for %s", metadata.CommitHash, hash)
		}
		if err := db.WriteCommitMetadata(ctx, r.repoDB, db.CommitWrite{
			Hash:         metadata.CommitHash,
			ParentHash:   metadata.ParentHash,
			ManifestHash: metadata.ManifestHash,
			AuthorName:   metadata.AuthorName,
			AuthorEmail:  metadata.AuthorEmail,
			Message:      metadata.Message,
			CreatedAtNS:  metadata.CreatedAtNS,
			Entries:      metadata.Entries,
			Files:        metadata.Files,
		}); err != nil {
			return FetchResult{}, err
		}
		fetched++
		if r.FetchProgress != nil {
			r.FetchProgress(FetchProgress{Commit: hash, Commits: fetched})
		}
		if metadata.ParentHash == "" {
			break
		}
		hash = metadata.ParentHash
	}

	now := time.Now().UnixNano()
	if err := db.SetUpstreamRef(ctx, r.repoDB, branch, ref.Commit, ref.Rev, now); err != nil {
		return FetchResult{}, err
	}
	return FetchResult{UpToDate: fetched == 0, CommitHash: ref.Commit}, nil
}

// fetchForLookup downloads metadata for a ref that a read-only command could
// not resolve locally. A commit prefix cannot name a branch, so it fetches the
// current branch instead.
func (r *Repo) fetchForLookup(ctx context.Context, ref string) error {
	if validCommitPrefix(ref) {
		_, err := r.Fetch(ctx)
		return err
	}
	_, err := r.fetchBranch(ctx, ref)
	return err
}

// resolveCommitForRead resolves a branch or commit prefix and, in server mode,
// fetches a missing ref once before giving up.
func (r *Repo) resolveCommitForRead(ctx context.Context, ref string) (string, error) {
	hash, err := r.resolveCommit(ctx, ref)
	if err != nil && r.Config.Mode == config.ModeServer {
		if fetchErr := r.fetchForLookup(ctx, ref); fetchErr == nil {
			hash, err = r.resolveCommit(ctx, ref)
		}
	}
	return hash, err
}

// ensureLocalBranch creates a local ref for a branch that only exists on the
// server, using the upstream ref when present and fetching the branch
// otherwise.
func (r *Repo) ensureLocalBranch(ctx context.Context, name string) error {
	upstream, err := db.GetUpstreamRef(ctx, r.repoDB, name)
	if errors.Is(err, db.ErrNotFound) {
		if _, err := r.fetchBranch(ctx, name); err != nil {
			return err
		}
		if upstream, err = db.GetUpstreamRef(ctx, r.repoDB, name); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	if err := db.CreateRef(ctx, r.repoDB, name, upstream.CommitHash, time.Now().UnixNano(), r.Config.Author.Name); err != nil {
		if _, getErr := db.GetRef(ctx, r.repoDB, name); getErr == nil {
			return nil
		}
		return err
	}
	return nil
}

type PushResult struct {
	UpToDate   bool
	Uploaded   int
	Pushed     int
	CommitHash string
}

// PushPlan reports what a push would send.
type PushPlan struct {
	UpToDate    bool
	Commits     int
	Objects     int
	ObjectBytes int64
	CommitHash  string
}

type pushTarget struct {
	client      *remote.Client
	localHash   string
	expectedRev int64
	chain       []string
}

// pushTarget resolves the local head, the server head and the commits between
// them. It contacts the server but changes nothing.
func (r *Repo) pushTarget(ctx context.Context) (pushTarget, error) {
	if err := r.requireServerMode("push"); err != nil {
		return pushTarget{}, err
	}
	if err := r.checkServerFormat(ctx); err != nil {
		return pushTarget{}, err
	}

	local, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		return pushTarget{}, fmt.Errorf("branch %q has no commits", r.Config.Branch)
	}
	if err != nil {
		return pushTarget{}, err
	}

	client := r.remoteClient()
	remoteRef, err := client.GetRef(ctx, r.Config.Branch)
	var base string
	var expectedRev int64
	switch {
	case err == nil:
		base = remoteRef.Commit
		expectedRev = remoteRef.Rev
	case errors.Is(err, remote.ErrRefNotFound):
	default:
		return pushTarget{}, err
	}

	chain, err := r.localChain(ctx, local.CommitHash, base)
	if err != nil {
		return pushTarget{}, err
	}
	return pushTarget{
		client:      client,
		localHash:   local.CommitHash,
		expectedRev: expectedRev,
		chain:       chain,
	}, nil
}

// Push uploads objects the server is missing, then the commits between the
// server head and the local branch, then advances the server branch with
// compare-and-swap.
func (r *Repo) Push(ctx context.Context) (PushResult, error) {
	target, err := r.pushTarget(ctx)
	if err != nil {
		return PushResult{}, err
	}
	if len(target.chain) == 0 {
		return PushResult{UpToDate: true, CommitHash: target.localHash}, nil
	}

	uploaded, err := r.uploadObjects(ctx, target.chain, newUploadTracker(r.UploadProgress))
	if err != nil {
		return PushResult{}, err
	}

	for _, hash := range target.chain {
		bundle, err := wire.FromCommit(ctx, r.repoDB, hash)
		if err != nil {
			return PushResult{}, fmt.Errorf("commit %s: %w", hash, err)
		}
		if err := target.client.PutCommit(ctx, hash, bundle); err != nil {
			return PushResult{}, fmt.Errorf("upload commit %s: %w", hash, err)
		}
	}

	ref, err := target.client.PutRef(ctx, r.Config.Branch, target.localHash, target.expectedRev)
	if errors.Is(err, remote.ErrConflict) {
		return PushResult{}, fmt.Errorf("branch %q moved on the server; pull and try again", r.Config.Branch)
	}
	if err != nil {
		return PushResult{}, err
	}

	now := time.Now().UnixNano()
	if err := db.SetUpstreamRef(ctx, r.repoDB, r.Config.Branch, ref.Commit, ref.Rev, now); err != nil {
		return PushResult{}, err
	}
	return PushResult{Uploaded: uploaded, Pushed: len(target.chain), CommitHash: target.localHash}, nil
}

// PushDryRun reports the objects and commits a push would send without
// uploading anything or moving the branch ref.
func (r *Repo) PushDryRun(ctx context.Context) (PushPlan, error) {
	target, err := r.pushTarget(ctx)
	if err != nil {
		return PushPlan{}, err
	}
	plan := PushPlan{Commits: len(target.chain), CommitHash: target.localHash}
	if len(target.chain) == 0 {
		plan.UpToDate = true
		return plan, nil
	}

	err = r.walkPushObjects(ctx, target.chain, func(sum string, size int64) error {
		info, err := r.store.Stat(ctx, objectKey(sum))
		if err == nil {
			if info.Size != size {
				return fmt.Errorf("object %s has size %d on the server, want %d", sum, info.Size, size)
			}
			return nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		plan.Objects++
		plan.ObjectBytes += size
		return nil
	})
	return plan, err
}

// uploadObjects makes sure every object referenced by the commits in chain
// exists on the server, reading missing ones from the local cache.
func (r *Repo) uploadObjects(ctx context.Context, chain []string, progress *uploadTracker) (int, error) {
	uploaded := 0
	err := r.walkPushObjects(ctx, chain, func(sum string, size int64) error {
		key := objectKey(sum)
		info, err := r.store.Stat(ctx, key)
		if err == nil {
			if info.Size != size {
				return fmt.Errorf("object %s has size %d on the server, want %d", sum, info.Size, size)
			}
			return nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		copied, err := r.uploadCachedObject(ctx, key, sum, size)
		if copied {
			uploaded++
			progress.done(sum, size)
		}
		return err
	})
	return uploaded, err
}

// walkPushObjects visits every object the commits in chain reference, once.
func (r *Repo) walkPushObjects(ctx context.Context, chain []string, visit func(sum string, size int64) error) error {
	seen := make(map[string]bool)
	visitOnce := func(sum string, size int64) error {
		if seen[sum] {
			return nil
		}
		seen[sum] = true
		return visit(sum, size)
	}

	for _, hash := range chain {
		bundle, err := wire.FromCommit(ctx, r.repoDB, hash)
		if err != nil {
			return fmt.Errorf("commit %s: %w", hash, err)
		}
		indexed := make(map[string]bool, len(bundle.Files))
		for _, idx := range bundle.Files {
			indexed[idx.File] = true
			for _, chunk := range idx.Chunks {
				if err := visitOnce(chunk.Hash, chunk.Size); err != nil {
					return fmt.Errorf("commit %s: %w", hash, err)
				}
			}
		}
		for _, entry := range bundle.Manifest.Entries {
			if indexed[entry.File] {
				continue
			}
			if err := visitOnce(entry.File, entry.Size); err != nil {
				return fmt.Errorf("commit %s: %w", hash, err)
			}
		}
	}
	return nil
}

func (r *Repo) uploadCachedObject(ctx context.Context, key, sum string, size int64) (bool, error) {
	rc, err := r.cache.Get(ctx, key)
	if errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("object %s is not in the local cache; commit it or pull it again", sum)
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = rc.Close() }()

	h := sha256.New()
	if err := r.store.Put(ctx, key, io.TeeReader(rc, h), size); err != nil {
		return false, err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return false, fmt.Errorf("cached object %s has hash %s", sum, got)
	}
	return true, nil
}

// localChain returns commits from head down to base, oldest first. An empty
// base requires the chain to reach a root commit.
func (r *Repo) localChain(ctx context.Context, head, base string) ([]string, error) {
	var chain []string
	cur := head
	for {
		if base != "" && cur == base {
			reverseStrings(chain)
			return chain, nil
		}
		commit, err := db.GetCommit(ctx, r.repoDB, cur)
		if err != nil {
			return nil, err
		}
		chain = append(chain, cur)
		if len(chain) > 100000 {
			return nil, errors.New("history is too long")
		}
		if commit.ParentHash == "" {
			if base == "" {
				reverseStrings(chain)
				return chain, nil
			}
			return nil, fmt.Errorf("the server branch has commits you do not have; run tome pull first")
		}
		cur = commit.ParentHash
	}
}

// isAncestor reports whether ancestor is in head's local history.
func (r *Repo) isAncestor(ctx context.Context, ancestor, head string) (bool, error) {
	cur := head
	for i := 0; i < 100000; i++ {
		if cur == ancestor {
			return true, nil
		}
		commit, err := db.GetCommit(ctx, r.repoDB, cur)
		if err != nil {
			return false, err
		}
		if commit.ParentHash == "" {
			return false, nil
		}
		cur = commit.ParentHash
	}
	return false, errors.New("history is too long")
}

// setLocalRef points the local branch at commit without checking out.
func (r *Repo) setLocalRef(ctx context.Context, commit string) error {
	_, err := db.SetRef(ctx, r.repoDB, r.Config.Branch, commit, time.Now().UnixNano(), r.Config.Author.Name)
	return err
}

// RemoteGC asks the server to prune unreachable metadata and objects. The
// local object cache is not pruned. When GCProgress is set, the server streams
// its own progress and each line is forwarded with the same stage names as the
// local pass.
func (r *Repo) RemoteGC(ctx context.Context, dryRun bool) (remote.GCResult, error) {
	if err := r.requireServerMode("gc"); err != nil {
		return remote.GCResult{}, err
	}
	var progress func(remote.GCProgress)
	if r.GCProgress != nil {
		progress = func(p remote.GCProgress) {
			r.GCProgress(GCProgress{
				Stage:     p.Stage,
				Commits:   p.Commits,
				Manifests: p.Manifests,
				Files:     p.Files,
				Objects:   p.Objects,
				Total:     p.Total,
				Bytes:     p.Bytes,
			})
		}
	}
	return r.remoteClient().GC(ctx, dryRun, nil, progress)
}

// ListRemoteRepos returns every repository on the server with its usage. It
// requires the server token.
func (r *Repo) ListRemoteRepos(ctx context.Context) (remote.RepoList, error) {
	if err := r.requireServerMode("remote list"); err != nil {
		return remote.RepoList{}, err
	}
	return r.remoteClient().ListRepos(ctx)
}

// ListRemoteBranches returns every branch of repo on the server, defaulting
// to this working copy's repository when repo is empty.
func (r *Repo) ListRemoteBranches(ctx context.Context, repo string) ([]remote.Branch, error) {
	if err := r.requireServerMode("remote branches"); err != nil {
		return nil, err
	}
	if repo == "" {
		repo = r.Config.Remote.Repo
	}
	client := remote.New(r.Config.Remote.Endpoint, repo, r.Config.Remote.Token)
	return client.ListBranches(ctx)
}

// DeleteRemoteRepo removes a repository's objects and metadata from the
// server. It requires the server token.
func (r *Repo) DeleteRemoteRepo(ctx context.Context, name string) error {
	if err := r.requireServerMode("remote remove"); err != nil {
		return err
	}
	return r.remoteClient().DeleteRepo(ctx, name)
}

func (r *Repo) remoteClient() *remote.Client {
	return remote.New(r.Config.Remote.Endpoint, r.Config.Remote.Repo, r.Config.Remote.Token)
}

// checkServerFormat refuses to exchange data with a server whose storage
// format this build does not support. A server that does not advertise a
// format predates the field and is assumed compatible.
func (r *Repo) checkServerFormat(ctx context.Context) error {
	health, err := r.remoteClient().Health(ctx)
	if err != nil {
		return fmt.Errorf("check server format: %w", err)
	}
	if health.Format != 0 && health.Format != version.Format {
		return fmt.Errorf(
			"server uses storage format %d; this client supports %d; upgrade tome",
			health.Format, version.Format)
	}
	return nil
}

func (r *Repo) requireServerMode(op string) error {
	if r.Config.Mode != config.ModeServer {
		return fmt.Errorf("%s requires server mode", op)
	}
	return nil
}

func reverseStrings(list []string) {
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
}

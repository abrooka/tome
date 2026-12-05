package repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/remote"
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
	if err := r.requireServerMode("fetch"); err != nil {
		return FetchResult{}, err
	}

	client := r.remoteClient()
	ref, err := client.GetRef(ctx, r.Config.Branch)
	if errors.Is(err, remote.ErrRefNotFound) {
		return FetchResult{}, fmt.Errorf("%w: %s", ErrRemoteBranchMissing, r.Config.Branch)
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
		if metadata.ParentHash == "" {
			break
		}
		hash = metadata.ParentHash
	}

	now := time.Now().UnixNano()
	if err := db.SetUpstreamRef(ctx, r.repoDB, r.Config.Branch, ref.Commit, ref.Rev, now); err != nil {
		return FetchResult{}, err
	}
	return FetchResult{UpToDate: fetched == 0, CommitHash: ref.Commit}, nil
}

type PushResult struct {
	UpToDate   bool
	Pushed     int
	CommitHash string
}

// Push uploads the commits between the server head and the local branch, then
// advances the server branch with compare-and-swap. Objects are uploaded when
// commits are created, so only metadata travels here.
func (r *Repo) Push(ctx context.Context) (PushResult, error) {
	if err := r.requireServerMode("push"); err != nil {
		return PushResult{}, err
	}

	local, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		return PushResult{}, fmt.Errorf("branch %q has no commits", r.Config.Branch)
	}
	if err != nil {
		return PushResult{}, err
	}

	client := r.remoteClient()
	remoteRef, err := client.GetRef(ctx, r.Config.Branch)
	base := ""
	var expectedRev int64
	switch {
	case err == nil:
		base = remoteRef.Commit
		expectedRev = remoteRef.Rev
	case errors.Is(err, remote.ErrRefNotFound):
	default:
		return PushResult{}, err
	}

	chain, err := r.localChain(ctx, local.CommitHash, base)
	if err != nil {
		return PushResult{}, err
	}
	if len(chain) == 0 {
		return PushResult{UpToDate: true, CommitHash: local.CommitHash}, nil
	}

	for _, hash := range chain {
		bundle, err := wire.FromCommit(ctx, r.repoDB, hash)
		if err != nil {
			return PushResult{}, fmt.Errorf("commit %s: %w", hash, err)
		}
		if err := client.PutCommit(ctx, hash, bundle); err != nil {
			return PushResult{}, fmt.Errorf("upload commit %s: %w", hash, err)
		}
	}

	ref, err := client.PutRef(ctx, r.Config.Branch, local.CommitHash, expectedRev)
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
	return PushResult{Pushed: len(chain), CommitHash: local.CommitHash}, nil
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
// local object cache is not pruned.
func (r *Repo) RemoteGC(ctx context.Context, dryRun bool) (remote.GCResult, error) {
	if err := r.requireServerMode("gc"); err != nil {
		return remote.GCResult{}, err
	}
	return r.remoteClient().GC(ctx, dryRun, nil)
}

func (r *Repo) remoteClient() *remote.Client {
	return remote.New(r.Config.Remote.Endpoint, r.Config.Remote.Repo, r.Config.Remote.Token)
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

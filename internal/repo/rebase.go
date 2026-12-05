package repo

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/meta"
	"github.com/abrooka/tome/internal/worktree"
)

// ConflictChoice is how a rebase resolves a path changed on both sides.
type ConflictChoice int

const (
	KeepLocal ConflictChoice = iota + 1
	TakeRemote
	KeepBoth
)

// Conflict describes one path that the local commit and the new base both
// changed to different content.
type Conflict struct {
	Path   string
	Ours   *db.ManifestEntry // nil when the local commit deleted the path
	Theirs *db.ManifestEntry // nil when the new base deleted the path
}

// RebaseOptions controls a rebase.
type RebaseOptions struct {
	Force bool
	// Resolve is called for each conflict. When nil, a rebase with conflicts
	// fails without changing the branch.
	Resolve func(Conflict) (ConflictChoice, error)
}

// RebaseResult reports what a rebase did.
type RebaseResult struct {
	UpToDate   bool
	Replayed   int
	CommitHash string
}

// RebasePlan reports what a rebase would replay. Conflicts lists the paths
// that would need a choice, and Blocked the work-tree changes that stop the
// rebase unless it is forced.
type RebasePlan struct {
	UpToDate  bool
	Commits   int
	Files     int
	Conflicts []string
	Blocked   []string
}

// RebaseConflictError lists the paths that need a conflict choice.
type RebaseConflictError struct {
	Paths []string
}

func (e *RebaseConflictError) Error() string {
	return "rebase stopped: both sides changed " + strings.Join(e.Paths, ", ")
}

// ErrRebaseAborted is returned when the resolver refuses to continue.
var ErrRebaseAborted = errors.New("rebase aborted")

// Rebase replays local commits onto the server head. Each commit is a full
// snapshot, so replay is a per-path three-way merge of manifests.
func (r *Repo) Rebase(ctx context.Context, opts RebaseOptions) (RebaseResult, error) {
	if err := r.requireServerMode("rebase"); err != nil {
		return RebaseResult{}, err
	}
	if err := r.resumeCheckout(ctx); err != nil {
		return RebaseResult{}, err
	}

	if _, err := r.Fetch(ctx); err != nil {
		if errors.Is(err, ErrRemoteBranchMissing) {
			return RebaseResult{}, fmt.Errorf("the server has no branch %q; push first", r.Config.Branch)
		}
		return RebaseResult{}, err
	}
	upstream, err := db.GetUpstreamRef(ctx, r.repoDB, r.Config.Branch)
	if err != nil {
		return RebaseResult{}, err
	}
	target := upstream.CommitHash

	local, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		// Only fetched commits; the local branch can fast-forward.
		if err := r.setLocalRef(ctx, target); err != nil {
			return RebaseResult{}, err
		}
		return RebaseResult{Replayed: 0, CommitHash: target}, nil
	}
	if err != nil {
		return RebaseResult{}, err
	}
	if local.CommitHash == target {
		return RebaseResult{UpToDate: true, CommitHash: target}, nil
	}

	behind, err := r.isAncestor(ctx, local.CommitHash, target)
	if err != nil {
		return RebaseResult{}, err
	}
	if behind {
		return RebaseResult{UpToDate: true, CommitHash: local.CommitHash}, nil
	}
	ahead, err := r.isAncestor(ctx, target, local.CommitHash)
	if err != nil {
		return RebaseResult{}, err
	}
	if ahead {
		return RebaseResult{UpToDate: true, CommitHash: local.CommitHash}, nil
	}

	replay, err := r.localChainTo(ctx, local.CommitHash, target)
	if err != nil {
		return RebaseResult{}, err
	}

	baseline, err := r.baselineEntries(ctx)
	if err != nil {
		return RebaseResult{}, err
	}
	if !opts.Force {
		if err := r.ensureCleanWorkTree(ctx, baseline, nil); err != nil {
			return RebaseResult{}, err
		}
	}

	theirs, err := r.entriesOf(ctx, target)
	if err != nil {
		return RebaseResult{}, err
	}
	newBase, written, err := r.replayOnto(ctx, replay, target, theirs, opts.Resolve,
		newRebaseTracker(r.RebaseProgress, len(replay)))
	if err != nil {
		r.discardReplays(context.WithoutCancel(ctx), written)
		return RebaseResult{}, err
	}

	if err := r.setLocalRef(ctx, newBase); err != nil {
		r.discardReplays(context.WithoutCancel(ctx), written)
		return RebaseResult{}, err
	}

	current, err := r.commitEntries(ctx, local.CommitHash)
	if err != nil {
		return RebaseResult{}, err
	}
	targetEntries, err := r.commitEntries(ctx, newBase)
	if err != nil {
		return RebaseResult{}, err
	}
	if err := r.checkout(ctx, newBase, current, manifestEntries(targetEntries)); err != nil {
		return RebaseResult{}, err
	}
	if err := r.recordCheckout(ctx, newBase); err != nil {
		return RebaseResult{}, err
	}
	return RebaseResult{Replayed: len(replay), CommitHash: newBase}, nil
}

// RebaseDryRun fetches the server head and simulates the replay without
// writing commits, moving the branch or touching the work tree. Conflicted
// paths are reported regardless of how they would be resolved.
func (r *Repo) RebaseDryRun(ctx context.Context, force bool) (RebasePlan, error) {
	if err := r.requireServerMode("rebase"); err != nil {
		return RebasePlan{}, err
	}
	if _, err := r.Fetch(ctx); err != nil {
		if errors.Is(err, ErrRemoteBranchMissing) {
			return RebasePlan{}, fmt.Errorf("the server has no branch %q; push first", r.Config.Branch)
		}
		return RebasePlan{}, err
	}
	upstream, err := db.GetUpstreamRef(ctx, r.repoDB, r.Config.Branch)
	if err != nil {
		return RebasePlan{}, err
	}
	target := upstream.CommitHash

	local, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		// Only fetched commits; a real rebase just advances the ref.
		return RebasePlan{UpToDate: true}, nil
	}
	if err != nil {
		return RebasePlan{}, err
	}
	if local.CommitHash == target {
		return RebasePlan{UpToDate: true}, nil
	}
	behind, err := r.isAncestor(ctx, local.CommitHash, target)
	if err != nil {
		return RebasePlan{}, err
	}
	if behind {
		return RebasePlan{UpToDate: true}, nil
	}
	ahead, err := r.isAncestor(ctx, target, local.CommitHash)
	if err != nil {
		return RebasePlan{}, err
	}
	if ahead {
		return RebasePlan{UpToDate: true}, nil
	}

	replay, err := r.localChainTo(ctx, local.CommitHash, target)
	if err != nil {
		return RebasePlan{}, err
	}
	plan := RebasePlan{Commits: len(replay)}
	if !force {
		baseline, err := r.baselineEntries(ctx)
		if err != nil {
			return RebasePlan{}, err
		}
		blocked, err := r.blockedPaths(ctx, baseline, nil)
		if err != nil {
			return RebasePlan{}, err
		}
		plan.Blocked = blocked
	}

	theirs, err := r.entriesOf(ctx, target)
	if err != nil {
		return RebasePlan{}, err
	}
	conflicts := make(map[string]bool)
	resolve := func(c Conflict) (ConflictChoice, error) {
		conflicts[c.Path] = true
		return KeepLocal, nil
	}
	for _, hash := range replay {
		commit, err := db.GetCommit(ctx, r.repoDB, hash)
		if err != nil {
			return RebasePlan{}, err
		}
		base, err := r.entriesOf(ctx, commit.ParentHash)
		if err != nil {
			return RebasePlan{}, err
		}
		ours, err := r.entriesOf(ctx, hash)
		if err != nil {
			return RebasePlan{}, err
		}
		merged, _, err := mergeManifests(base, ours, theirs, resolve)
		if err != nil {
			return RebasePlan{}, err
		}
		theirs = merged
	}
	plan.Conflicts = make([]string, 0, len(conflicts))
	for path := range conflicts {
		plan.Conflicts = append(plan.Conflicts, path)
	}
	sort.Strings(plan.Conflicts)

	current, err := r.commitEntries(ctx, local.CommitHash)
	if err != nil {
		return RebasePlan{}, err
	}
	plan.Files = countManifestChanges(current, manifestEntries(theirs))
	return plan, nil
}

// replayOnto merges each local commit onto parent and records the result. It
// returns the commits it wrote even when it stops early, so a caller can
// discard them.
func (r *Repo) replayOnto(ctx context.Context, commits []string, parent string,
	theirs map[string]db.ManifestEntry, resolve func(Conflict) (ConflictChoice, error),
	tracker *rebaseTracker,
) (string, []db.CommitWrite, error) {
	var written []db.CommitWrite
	for _, hash := range commits {
		commit, err := db.GetCommit(ctx, r.repoDB, hash)
		if err != nil {
			return parent, written, err
		}
		base, err := r.entriesOf(ctx, commit.ParentHash)
		if err != nil {
			return parent, written, err
		}
		ours, err := r.entriesOf(ctx, hash)
		if err != nil {
			return parent, written, err
		}

		merged, conflicts, err := mergeManifests(base, ours, theirs, resolve)
		if err != nil {
			return parent, written, err
		}
		if len(conflicts) > 0 {
			return parent, written, &RebaseConflictError{Paths: conflicts}
		}

		entries := sortedEntries(merged)
		manifest := meta.Manifest{Entries: entries, Schema: meta.SchemaVersion}
		_, manifestHash, err := manifest.Encode()
		if err != nil {
			return parent, written, err
		}
		newCommit := meta.Commit{
			Author:    meta.Author{Email: commit.AuthorEmail, Name: commit.AuthorName},
			CreatedAt: time.Unix(0, commit.CreatedAtNS).UTC(),
			Manifest:  manifestHash,
			Message:   commit.Message,
			Parent:    parent,
			Schema:    meta.SchemaVersion,
		}
		_, commitHash, err := newCommit.Encode()
		if err != nil {
			return parent, written, err
		}

		records := make([]db.ManifestEntry, len(entries))
		for i, e := range entries {
			records[i] = db.ManifestEntry{
				Path:     e.Path,
				PathFold: worktree.FoldPath(e.Path),
				FileHash: e.File,
				Size:     e.Size,
				MTimeNS:  timeNS(e.MTime),
				Mode:     e.Mode,
			}
		}
		write := db.CommitWrite{
			Hash:         commitHash,
			ParentHash:   parent,
			ManifestHash: manifestHash,
			AuthorName:   commit.AuthorName,
			AuthorEmail:  commit.AuthorEmail,
			Message:      commit.Message,
			CreatedAtNS:  commit.CreatedAtNS,
			Entries:      records,
		}
		if err := db.WriteCommitMetadata(ctx, r.repoDB, write); err != nil {
			return parent, written, err
		}

		written = append(written, write)
		parent = commitHash
		theirs = merged
		tracker.done(commitHash)
	}
	return parent, written, nil
}

// discardReplays removes replay metadata written before a rebase stopped.
// Commits and manifests reachable from a branch are kept, as are file records,
// which the original local commits still reference. Cleanup is best effort:
// the rebase error is what the caller reports.
func (r *Repo) discardReplays(ctx context.Context, written []db.CommitWrite) {
	if len(written) == 0 {
		return
	}
	reachableCommits := make(map[string]bool)
	reachableManifests := make(map[string]bool)
	refs, err := db.ListRefs(ctx, r.repoDB)
	if err != nil {
		return
	}
	for _, ref := range refs {
		for hash := ref.CommitHash; hash != "" && !reachableCommits[hash]; {
			reachableCommits[hash] = true
			commit, err := db.GetCommit(ctx, r.repoDB, hash)
			if err != nil {
				return
			}
			reachableManifests[commit.ManifestHash] = true
			hash = commit.ParentHash
		}
	}

	var prune db.PruneSet
	seenManifests := make(map[string]bool)
	for _, write := range written {
		if !reachableCommits[write.Hash] {
			prune.Commits = append(prune.Commits, write.Hash)
		}
		if !reachableManifests[write.ManifestHash] && !seenManifests[write.ManifestHash] {
			seenManifests[write.ManifestHash] = true
			prune.Manifests = append(prune.Manifests, write.ManifestHash)
		}
	}
	_ = db.PruneMetadata(ctx, r.repoDB, prune)
}

// localChainTo returns local commits from head down to base exclusive, oldest
// first. It fails when the histories do not share base.
func (r *Repo) localChainTo(ctx context.Context, head, base string) ([]string, error) {
	remoteChain := make(map[string]bool)
	for cur := base; cur != ""; {
		remoteChain[cur] = true
		commit, err := db.GetCommit(ctx, r.repoDB, cur)
		if err != nil {
			return nil, err
		}
		cur = commit.ParentHash
	}

	var chain []string
	for cur := head; cur != ""; {
		if remoteChain[cur] {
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
		cur = commit.ParentHash
	}
	return nil, errors.New("local and server histories are unrelated")
}

func (r *Repo) entriesOf(ctx context.Context, commitHash string) (map[string]db.ManifestEntry, error) {
	return r.commitEntries(ctx, commitHash)
}

func manifestEntries(entries map[string]db.ManifestEntry) []db.ManifestEntry {
	out := make([]db.ManifestEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func sortedEntries(entries map[string]db.ManifestEntry) []meta.Entry {
	out := make([]meta.Entry, 0, len(entries))
	for _, e := range manifestEntries(entries) {
		out = append(out, meta.Entry{
			File:  e.FileHash,
			Mode:  e.Mode,
			MTime: mtime(e.MTimeNS),
			Path:  e.Path,
			Size:  e.Size,
		})
	}
	return out
}

// mergeManifests applies the three-way table from the design to every path.
// Paths with conflicting changes are collected and the merged map is left
// unchanged for them, so a retry with a resolver sees the original state.
func mergeManifests(base, ours, theirs map[string]db.ManifestEntry, resolve func(Conflict) (ConflictChoice, error)) (map[string]db.ManifestEntry, []string, error) {
	paths := make(map[string]bool)
	for p := range base {
		paths[p] = true
	}
	for p := range ours {
		paths[p] = true
	}
	for p := range theirs {
		paths[p] = true
	}
	ordered := make([]string, 0, len(paths))
	for p := range paths {
		ordered = append(ordered, p)
	}
	sort.Strings(ordered)

	merged := make(map[string]db.ManifestEntry, len(paths))
	var conflicts []string

	for _, p := range ordered {
		b, bok := base[p]
		o, ook := ours[p]
		t, tok := theirs[p]

		oursChanged := !sameEntry(o, ook, b, bok)
		theirsChanged := !sameEntry(t, tok, b, bok)

		switch {
		case !oursChanged:
			if tok {
				merged[p] = t
			}
		case !theirsChanged:
			if ook {
				merged[p] = o
			}
		case sameEntry(o, ook, t, tok):
			if ook {
				merged[p] = o
			}
		default:
			if resolve == nil {
				conflicts = append(conflicts, p)
				continue
			}
			choice, err := resolve(Conflict{Path: p, Ours: entryPtr(o, ook), Theirs: entryPtr(t, tok)})
			if err != nil {
				return nil, nil, err
			}
			switch choice {
			case KeepLocal:
				if ook {
					merged[p] = o
				}
			case TakeRemote:
				if tok {
					merged[p] = t
				}
			case KeepBoth:
				if ook {
					merged[p] = o
				}
				if tok {
					dst := p
					if ook {
						dst = freeConflictPath(p, paths, merged)
					}
					renamed := t
					renamed.Path = dst
					renamed.PathFold = worktree.FoldPath(dst)
					merged[dst] = renamed
				}
			default:
				return nil, nil, fmt.Errorf("unknown conflict choice for %s", p)
			}
		}
	}
	return merged, conflicts, nil
}

func sameEntry(a db.ManifestEntry, aok bool, b db.ManifestEntry, bok bool) bool {
	if aok != bok {
		return false
	}
	if !aok {
		return true
	}
	return a.FileHash == b.FileHash && a.Mode == b.Mode
}

func entryPtr(e db.ManifestEntry, ok bool) *db.ManifestEntry {
	if !ok {
		return nil
	}
	return &e
}

// freeConflictPath returns path with ".remote" before the extension, adding a
// counter if that name is already taken.
func freeConflictPath(p string, reserved map[string]bool, merged map[string]db.ManifestEntry) string {
	dir, file := path.Split(p)
	ext := path.Ext(file)
	stem := strings.TrimSuffix(file, ext)
	for i := 0; ; i++ {
		name := stem + ".remote" + ext
		if i > 0 {
			name = fmt.Sprintf("%s.remote-%d%s", stem, i, ext)
		}
		candidate := dir + name
		if !reserved[candidate] && merged[candidate].Path == "" {
			return candidate
		}
	}
}

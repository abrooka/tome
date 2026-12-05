package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/abrooka/tome/internal/chunker"
	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/fsinfo"
)

var (
	ErrAlreadyOnBranch = errors.New("already on that branch")
	ErrDirtyWorkTree   = errors.New("working tree has local changes")
	ErrNoPrevious      = errors.New("no previous branch")
)

type SwitchOptions struct {
	Force bool
}

// SwitchPlan reports what a switch would change in the work tree.
type SwitchPlan struct {
	AlreadyOn  bool
	Branch     string
	Files      int
	Conflicts  []string
	Locked     []string
	CommitHash string
}

// SwitchDryRun reports the files a switch would change and the local paths
// that would block it, without creating a local ref, touching the work tree or
// changing the current branch. In server mode it fetches an upstream-only
// branch first.
func (r *Repo) SwitchDryRun(ctx context.Context, name string, force bool) (SwitchPlan, error) {
	branch := name
	if name == "-" {
		if r.Config.PreviousBranch == "" {
			return SwitchPlan{}, ErrNoPrevious
		}
		branch = r.Config.PreviousBranch
	}
	if !config.ValidBranchName(branch) {
		return SwitchPlan{}, fmt.Errorf("invalid branch name %q", branch)
	}
	if branch == r.Config.Branch {
		return SwitchPlan{AlreadyOn: true, Branch: branch}, nil
	}

	hash, err := r.switchTarget(ctx, branch)
	if err != nil {
		return SwitchPlan{}, err
	}
	commit, err := db.GetCommit(ctx, r.repoDB, hash)
	if errors.Is(err, db.ErrNotFound) {
		return SwitchPlan{}, fmt.Errorf("branch %q points to missing commit %s", branch, hash)
	}
	if err != nil {
		return SwitchPlan{}, err
	}
	target, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return SwitchPlan{}, err
	}
	current, err := r.baselineEntries(ctx)
	if err != nil {
		return SwitchPlan{}, err
	}

	var conflicts []string
	if !force {
		conflicts, err = r.blockedPaths(ctx, current, entryMap(target))
		if err != nil {
			return SwitchPlan{}, err
		}
	}
	changes := changedPaths(current, target)
	return SwitchPlan{
		Branch:     branch,
		Files:      len(changes),
		Conflicts:  conflicts,
		Locked:     r.lockedPaths(changes),
		CommitHash: hash,
	}, nil
}

// switchTarget resolves a branch to its commit without creating a local ref.
// In server mode a branch that exists only upstream is fetched.
func (r *Repo) switchTarget(ctx context.Context, branch string) (string, error) {
	ref, err := db.GetRef(ctx, r.repoDB, branch)
	if err == nil {
		return ref.CommitHash, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return "", err
	}
	if r.Config.Mode != config.ModeServer {
		return "", fmt.Errorf("branch %q does not exist", branch)
	}

	upstream, err := db.GetUpstreamRef(ctx, r.repoDB, branch)
	if errors.Is(err, db.ErrNotFound) {
		if _, err := r.fetchBranch(ctx, branch); err != nil {
			if errors.Is(err, ErrRemoteBranchMissing) {
				return "", fmt.Errorf("branch %q does not exist", branch)
			}
			return "", err
		}
		upstream, err = db.GetUpstreamRef(ctx, r.repoDB, branch)
	}
	if err != nil {
		return "", err
	}
	return upstream.CommitHash, nil
}

// Switch changes the current branch and checks out its snapshot. The name "-"
// switches to the branch that was checked out before this one.
func (r *Repo) Switch(ctx context.Context, name string, opts SwitchOptions) error {
	branch := name
	if name == "-" {
		if r.Config.PreviousBranch == "" {
			return ErrNoPrevious
		}
		branch = r.Config.PreviousBranch
	}
	if !config.ValidBranchName(branch) {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	if err := r.resumeCheckout(ctx); err != nil {
		return err
	}
	if branch == r.Config.Branch {
		return ErrAlreadyOnBranch
	}

	ref, err := db.GetRef(ctx, r.repoDB, branch)
	if errors.Is(err, db.ErrNotFound) && r.Config.Mode == config.ModeServer {
		switch ensureErr := r.ensureLocalBranch(ctx, branch); {
		case ensureErr == nil:
			ref, err = db.GetRef(ctx, r.repoDB, branch)
		case errors.Is(ensureErr, ErrRemoteBranchMissing):
		default:
			return ensureErr
		}
	}
	if errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("branch %q does not exist", branch)
	}
	if err != nil {
		return err
	}
	commit, err := db.GetCommit(ctx, r.repoDB, ref.CommitHash)
	if errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("branch %q points to missing commit %s", branch, ref.CommitHash)
	}
	if err != nil {
		return err
	}
	target, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return err
	}

	current, err := r.baselineEntries(ctx)
	if err != nil {
		return err
	}

	if !opts.Force {
		if err := r.ensureCleanWorkTree(ctx, current, entryMap(target)); err != nil {
			return err
		}
	}

	if err := r.checkout(ctx, ref.CommitHash, current, target); err != nil {
		return err
	}
	if err := r.recordCheckout(ctx, ref.CommitHash); err != nil {
		return err
	}

	r.Config.PreviousBranch = r.Config.Branch
	r.Config.Branch = branch
	if err := config.Save(filepath.Join(r.Worktree, ".tome", "config.toml"), r.Config); err != nil {
		return err
	}
	return nil
}

// checkout plans and records a journal, then executes it. Paths that already
// match the target are not journaled; deletes run after writes.
func (r *Repo) checkout(ctx context.Context, targetCommit string, current map[string]db.ManifestEntry, target []db.ManifestEntry) error {
	index, err := db.LoadWorkIndex(ctx, r.meta)
	if err != nil {
		return err
	}

	id := newCheckoutID()
	now := time.Now().UnixNano()
	targetPaths := make(map[string]bool, len(target))
	var ops []db.CheckoutOp
	for _, e := range target {
		targetPaths[e.Path] = true
		abs := r.absPath(e.Path)
		if entry, ok := index[e.Path]; ok && upToDate(entry, abs, e) {
			continue
		}
		seq := int64(len(ops))
		ops = append(ops, db.CheckoutOp{
			ID:          checkoutOpID(id, seq),
			CheckoutID:  id,
			Seq:         seq,
			Path:        e.Path,
			Action:      "write",
			FileHash:    e.FileHash,
			TempPath:    checkoutTempPath(abs, id, seq),
			State:       "pending",
			UpdatedAtNS: now,
		})
	}

	var stale []string
	for path := range current {
		if !targetPaths[path] {
			stale = append(stale, path)
		}
	}
	sort.Strings(stale)
	for _, path := range stale {
		seq := int64(len(ops))
		ops = append(ops, db.CheckoutOp{
			ID:          checkoutOpID(id, seq),
			CheckoutID:  id,
			Seq:         seq,
			Path:        path,
			Action:      "delete",
			State:       "pending",
			UpdatedAtNS: now,
		})
	}
	if len(ops) == 0 {
		return nil
	}
	if err := r.preflightCheckout(ops); err != nil {
		return err
	}

	rec := db.CheckoutRecord{ID: id, TargetCommit: targetCommit, State: "running", StartedAtNS: now}
	if err := db.StartCheckout(ctx, r.meta, rec, ops); err != nil {
		return err
	}
	return r.runCheckout(ctx, rec, target, ops, newProgressTracker(r.Progress, len(ops)))
}

// preflightCheckout reports destination paths that an open handle prevents
// from being replaced, before the journal touches anything. POSIX systems
// replace open files without trouble, so this only names paths on Windows.
func (r *Repo) preflightCheckout(ops []db.CheckoutOp) error {
	var locked []string
	for _, op := range ops {
		if op.Action != "write" && op.Action != "delete" {
			continue
		}
		if fsinfo.Locked(r.absPath(op.Path)) {
			locked = append(locked, op.Path)
		}
	}
	if len(locked) > 0 {
		return fmt.Errorf("close these files before checkout: %s", strings.Join(locked, ", "))
	}
	return nil
}

func upToDate(entry db.WorkIndexEntry, abs string, e db.ManifestEntry) bool {
	if entry.FileHash != e.FileHash || entry.MTimeNS != e.MTimeNS {
		return false
	}
	info, err := fsinfo.Stat(abs)
	if err != nil {
		return false
	}
	return info.CTimeNS != 0 && info.FileID != "" &&
		info.Size == entry.Size &&
		info.MTimeNS == entry.MTimeNS &&
		info.CTimeNS == entry.CTimeNS &&
		info.FileID == entry.FileID
}

func (r *Repo) materialize(ctx context.Context, e db.ManifestEntry, abs, tmp string, progress *progressTracker) error {
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	_ = os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp) }()

	written, err := r.copyContent(ctx, e, progress.writer(f, e.Path))
	if err != nil {
		_ = f.Close()
		return err
	}
	if written != e.Size {
		_ = f.Close()
		return fmt.Errorf("wrote %d bytes, want %d", written, e.Size)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	if err := os.Chmod(tmp, os.FileMode(e.Mode)); err != nil {
		return err
	}
	if e.MTimeNS != 0 {
		mtime := time.Unix(0, e.MTimeNS)
		if err := os.Chtimes(tmp, mtime, mtime); err != nil {
			return err
		}
	}
	return os.Rename(tmp, abs)
}

// copyContent writes the file bytes and verifies the whole-file hash.
func (r *Repo) copyContent(ctx context.Context, e db.ManifestEntry, dst io.Writer) (int64, error) {
	record, err := db.GetFile(ctx, r.repoDB, e.FileHash)
	if errors.Is(err, db.ErrNotFound) {
		return 0, fmt.Errorf("missing file metadata for %s", e.FileHash)
	}
	if err != nil {
		return 0, err
	}

	h := sha256.New()
	out := io.MultiWriter(dst, h)
	var n int64
	switch record.Layout {
	case "whole":
		rc, err := r.openObject(ctx, e.FileHash)
		if err != nil {
			return 0, err
		}
		n, err = io.Copy(out, rc)
		closeErr := rc.Close()
		if err != nil {
			return 0, err
		}
		if closeErr != nil {
			return 0, closeErr
		}
	case "chunked":
		chunks := make([]chunker.Chunk, len(record.Chunks))
		for i, c := range record.Chunks {
			chunks[i] = chunker.Chunk{Hash: c.Hash, Size: c.Size}
		}
		if err := r.prefetchChunks(ctx, chunks); err != nil {
			return 0, err
		}
		n, err = chunker.Assemble(out, chunks, func(sum string) (io.ReadCloser, error) {
			return r.openObject(ctx, sum)
		})
		if err != nil {
			// A corrupted cache chunk must not be reused on retry; the remote
			// copy is the authority.
			for _, c := range chunks {
				r.evictFromCache(c.Hash)
			}
			return 0, err
		}
	default:
		return 0, fmt.Errorf("unknown file layout %q", record.Layout)
	}

	if got := hex.EncodeToString(h.Sum(nil)); got != e.FileHash {
		r.evictFromCache(e.FileHash)
		return 0, fmt.Errorf("content hash %s, want %s", got, e.FileHash)
	}
	return n, nil
}

func (r *Repo) absPath(rel string) string {
	return filepath.Join(r.Worktree, filepath.FromSlash(rel))
}

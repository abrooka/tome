package repo

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/meta"
)

// checkoutBaseline returns the commit the work tree last matched.
func (r *Repo) checkoutBaseline(ctx context.Context) (string, bool, error) {
	state, err := db.GetCheckoutState(ctx, r.meta)
	if errors.Is(err, db.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return state.CommitHash, true, nil
}

// baselineEntries returns the manifest of the last checkout, falling back to
// the branch head when no checkout has been recorded yet.
func (r *Repo) baselineEntries(ctx context.Context) (map[string]db.ManifestEntry, error) {
	baseline, ok, err := r.checkoutBaseline(ctx)
	if err != nil {
		return nil, err
	}
	if ok {
		return r.commitEntries(ctx, baseline)
	}
	return r.headEntries(ctx)
}

// ensureCleanWorkTree reports modified or deleted tracked paths, and untracked
// paths that the target snapshot would overwrite with different content. An
// untracked path whose content and mode already match the target is left alone.
// Other untracked files are not blocking, except that a nil target treats every
// untracked path as blocking.
func (r *Repo) ensureCleanWorkTree(ctx context.Context, baseline, target map[string]db.ManifestEntry) error {
	blocked, err := r.blockedPaths(ctx, baseline, target)
	if err != nil {
		return err
	}
	if len(blocked) > 0 {
		return fmt.Errorf("%w: commit them or use --force", ErrDirtyWorkTree)
	}
	return nil
}

// blockedPaths returns the sorted paths that keep the work tree from being
// reconciled with the target, using the same rules as ensureCleanWorkTree.
func (r *Repo) blockedPaths(ctx context.Context, baseline, target map[string]db.ManifestEntry) ([]string, error) {
	entries, err := r.snapshot(ctx, false)
	if err != nil {
		return nil, err
	}
	snapshot := make(map[string]meta.Entry, len(entries))
	for _, e := range entries {
		snapshot[e.Path] = e
	}
	var blocked []string
	for _, change := range diffEntries(entries, baseline) {
		switch change.Kind {
		case ChangeModified, ChangeDeleted:
			blocked = append(blocked, change.Path)
		case ChangeAdded:
			if target == nil {
				blocked = append(blocked, change.Path)
				continue
			}
			if want, ok := target[change.Path]; ok {
				if have := snapshot[change.Path]; have.File != want.FileHash || have.Mode != want.Mode {
					blocked = append(blocked, change.Path)
				}
			}
		}
	}
	sort.Strings(blocked)
	return blocked, nil
}

// entryMap indexes manifest entries by path.
func entryMap(entries []db.ManifestEntry) map[string]db.ManifestEntry {
	m := make(map[string]db.ManifestEntry, len(entries))
	for _, e := range entries {
		m[e.Path] = e
	}
	return m
}

func (r *Repo) recordCheckout(ctx context.Context, commitHash string) error {
	return db.SetCheckoutState(ctx, r.meta, commitHash, time.Now().UnixNano())
}

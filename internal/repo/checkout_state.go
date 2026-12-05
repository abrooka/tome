package repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/abrooka/tome/internal/db"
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

func (r *Repo) ensureCleanWorkTree(ctx context.Context, baseline map[string]db.ManifestEntry) error {
	entries, err := r.snapshot(ctx, false)
	if err != nil {
		return err
	}
	if changes := diffEntries(entries, baseline); len(changes) > 0 {
		return fmt.Errorf("%w: commit them or use --force", ErrDirtyWorkTree)
	}
	return nil
}

func (r *Repo) recordCheckout(ctx context.Context, commitHash string) error {
	return db.SetCheckoutState(ctx, r.meta, commitHash, time.Now().UnixNano())
}

package repo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/fsinfo"
	"github.com/abrooka/tome/internal/worktree"
)

// resumeCheckout completes an interrupted checkout recorded in this work tree.
// The journal records which operations already finished, so only the rest are
// replayed; materializing an already-written file is harmless as well.
func (r *Repo) resumeCheckout(ctx context.Context) error {
	rec, err := db.LatestOpenCheckout(ctx, r.meta)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	ops, err := db.ListCheckoutOps(ctx, r.meta, rec.ID)
	if err != nil {
		return err
	}

	commit, err := db.GetCommit(ctx, r.repoDB, rec.TargetCommit)
	if errors.Is(err, db.ErrNotFound) {
		// The target is gone, so the journal cannot be completed. Drop it and
		// let the dirty guard protect whatever the interrupted run left.
		for _, op := range ops {
			if op.TempPath != "" {
				_ = os.Remove(op.TempPath)
			}
		}
		return db.FinishCheckout(ctx, r.meta, rec.ID, "aborted", time.Now().UnixNano())
	}
	if err != nil {
		return err
	}
	target, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return err
	}

	pending := 0
	for _, op := range ops {
		if op.State != "done" {
			pending++
		}
	}
	if err := r.runCheckout(ctx, rec, target, ops, newProgressTracker(r.Progress, pending)); err != nil {
		return err
	}
	return r.recordCheckout(ctx, rec.TargetCommit)
}

// runCheckout executes the pending operations of a journal and then refreshes
// the work index. A failed operation marks both the operation and the journal,
// so the next switch or pull retries from there.
func (r *Repo) runCheckout(ctx context.Context, rec db.CheckoutRecord, target []db.ManifestEntry, ops []db.CheckoutOp, progress *progressTracker) error {
	byPath := make(map[string]db.ManifestEntry, len(target))
	for _, e := range target {
		byPath[e.Path] = e
	}

	for _, op := range ops {
		if op.State == "done" {
			continue
		}
		if err := r.runCheckoutOp(ctx, op, byPath[op.Path], progress); err != nil {
			now := time.Now().UnixNano()
			_ = db.SetCheckoutOpState(ctx, r.meta, op.ID, "failed", err.Error(), now)
			_ = db.FinishCheckout(ctx, r.meta, rec.ID, "failed", now)
			return fmt.Errorf("%s: %w", op.Path, err)
		}
		if err := db.SetCheckoutOpState(ctx, r.meta, op.ID, "done", "", time.Now().UnixNano()); err != nil {
			return err
		}
		progress.done(op.Path)
	}

	var upserts []db.WorkIndexEntry
	var deletes []string
	for _, op := range ops {
		if op.Action == "delete" {
			deletes = append(deletes, op.Path)
			continue
		}
		info, err := fsinfo.Stat(r.absPath(op.Path))
		if err != nil {
			return err
		}
		upserts = append(upserts, db.WorkIndexEntry{
			Path:        op.Path,
			PathFold:    worktree.FoldPath(op.Path),
			Size:        info.Size,
			MTimeNS:     info.MTimeNS,
			CTimeNS:     info.CTimeNS,
			FileID:      info.FileID,
			Mode:        byPath[op.Path].Mode,
			FileHash:    op.FileHash,
			IndexedAtNS: time.Now().UnixNano(),
		})
	}
	if err := db.UpdateWorkIndex(ctx, r.meta, upserts, deletes); err != nil {
		return err
	}
	return db.FinishCheckout(ctx, r.meta, rec.ID, "done", time.Now().UnixNano())
}

func (r *Repo) runCheckoutOp(ctx context.Context, op db.CheckoutOp, e db.ManifestEntry, progress *progressTracker) error {
	switch op.Action {
	case "write":
		return r.materialize(ctx, e, r.absPath(op.Path), op.TempPath, progress)
	case "delete":
		if err := os.Remove(r.absPath(op.Path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	default:
		return fmt.Errorf("unknown checkout action %q", op.Action)
	}
}

func newCheckoutID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

func checkoutOpID(checkoutID string, seq int64) string {
	return checkoutID + "-" + strconv.FormatInt(seq, 10)
}

// checkoutTempPath is deterministic so a resumed checkout can remove a temp
// file left behind by an interrupted write.
func checkoutTempPath(abs, checkoutID string, seq int64) string {
	return filepath.Join(filepath.Dir(abs), ".tome-checkout-"+checkoutID+"-"+strconv.FormatInt(seq, 10))
}

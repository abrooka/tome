package repo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/fsinfo"
	"github.com/abrooka/tome/internal/hash"
	"github.com/abrooka/tome/internal/worktree"
)

// RestorePlan reports what a restore would write.
type RestorePlan struct {
	CommitHash string
	Files      []string
	Unchanged  []string
	Blocked    []string
}

// RestoreDryRun reports the files a restore would write, which already match,
// and which differ from the work tree. Differing files land in Files when
// force is set and in Blocked otherwise. It writes nothing.
func (r *Repo) RestoreDryRun(ctx context.Context, ref, filePath string, force bool) (RestorePlan, error) {
	commitHash, targets, err := r.restoreTargets(ctx, ref, filePath)
	if err != nil {
		return RestorePlan{}, err
	}

	plan := RestorePlan{CommitHash: commitHash}
	for _, e := range targets {
		abs := r.absPath(e.Path)
		missing, same, err := r.restoreTargetState(abs, e)
		if err != nil {
			return RestorePlan{}, err
		}
		write := missing
		switch {
		case same:
			plan.Unchanged = append(plan.Unchanged, e.Path)
		case !missing && !force:
			plan.Blocked = append(plan.Blocked, e.Path)
		default:
			write = true
		}
		if write && fsinfo.Locked(abs) {
			return RestorePlan{}, fmt.Errorf("close %s before restoring it", e.Path)
		}
		if write {
			plan.Files = append(plan.Files, e.Path)
		}
	}
	return plan, nil
}

// Restore writes one file, or every file below a directory, from ref's
// snapshot back into the work tree and refreshes the stat entries. Files whose
// current bytes differ from the snapshot are only replaced when force is set.
// Every target is validated before anything is written. It returns the
// restored paths.
func (r *Repo) Restore(ctx context.Context, ref, filePath string, force bool) ([]string, error) {
	if err := r.resumeCheckout(ctx); err != nil {
		return nil, err
	}
	_, targets, err := r.restoreTargets(ctx, ref, filePath)
	if err != nil {
		return nil, err
	}

	type restorePlan struct {
		entry db.ManifestEntry
		abs   string
		write bool
	}
	plans := make([]restorePlan, 0, len(targets))
	for _, e := range targets {
		abs := r.absPath(e.Path)
		missing, same, err := r.restoreTargetState(abs, e)
		if err != nil {
			return nil, err
		}
		write := missing
		if !missing && !same {
			if !force {
				return nil, fmt.Errorf("%q has local changes; use --force to overwrite", e.Path)
			}
			write = true
		}
		if write && fsinfo.Locked(abs) {
			return nil, fmt.Errorf("close %s before restoring it", e.Path)
		}
		plans = append(plans, restorePlan{entry: e, abs: abs, write: write})
	}

	restored := make([]string, 0, len(plans))
	upserts := make([]db.WorkIndexEntry, 0, len(plans))
	writes := 0
	for _, p := range plans {
		if p.write {
			writes++
		}
	}
	progress := newProgressTracker(r.Progress, writes)
	for _, p := range plans {
		if p.write {
			tmp := filepath.Join(filepath.Dir(p.abs), ".tome-restore-"+newCheckoutID())
			if err := r.materialize(ctx, p.entry, p.abs, tmp, progress); err != nil {
				return restored, err
			}
			progress.done(p.entry.Path)
		}
		stat, err := fsinfo.Stat(p.abs)
		if err != nil {
			return restored, err
		}
		upserts = append(upserts, db.WorkIndexEntry{
			Path:        p.entry.Path,
			PathFold:    worktree.FoldPath(p.entry.Path),
			Size:        stat.Size,
			MTimeNS:     stat.MTimeNS,
			CTimeNS:     stat.CTimeNS,
			FileID:      stat.FileID,
			Mode:        p.entry.Mode,
			FileHash:    p.entry.FileHash,
			IndexedAtNS: time.Now().UnixNano(),
		})
		restored = append(restored, p.entry.Path)
	}
	if err := db.UpdateWorkIndex(ctx, r.meta, upserts, nil); err != nil {
		return restored, err
	}
	return restored, nil
}

// restoreTargets resolves ref's manifest and the entries a restore would
// touch.
func (r *Repo) restoreTargets(ctx context.Context, ref, filePath string) (string, []db.ManifestEntry, error) {
	commitHash, entries, err := r.manifestAt(ctx, ref)
	if err != nil {
		return "", nil, err
	}
	want := path.Clean(filepath.ToSlash(filePath))
	targets := restoreMatches(entries, want)
	if len(targets) == 0 {
		return "", nil, fmt.Errorf("%q is not in commit %s", filePath, commitHash)
	}
	return commitHash, targets, nil
}

// restoreTargetState reports whether abs is missing and whether its bytes
// already match e. A directory in the work tree is an error.
func (r *Repo) restoreTargetState(abs string, e db.ManifestEntry) (missing, same bool, err error) {
	info, statErr := os.Stat(abs)
	switch {
	case statErr == nil && info.IsDir():
		return false, false, fmt.Errorf("%q is a directory in the work tree", e.Path)
	case statErr == nil:
		sum, _, err := hash.File(abs)
		if err != nil {
			return false, false, err
		}
		return false, sum == e.FileHash, nil
	case !errors.Is(statErr, fs.ErrNotExist):
		return false, false, statErr
	}
	return true, false, nil
}

// restoreMatches prefers an exact path; otherwise it matches every entry below
// want as a directory.
func restoreMatches(entries []db.ManifestEntry, want string) []db.ManifestEntry {
	for _, e := range entries {
		if e.Path == want {
			return []db.ManifestEntry{e}
		}
	}
	prefix := want + "/"
	var out []db.ManifestEntry
	for _, e := range entries {
		if strings.HasPrefix(e.Path, prefix) {
			out = append(out, e)
		}
	}
	return out
}

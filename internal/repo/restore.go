package repo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/fsinfo"
	"github.com/abrooka/tome/internal/hash"
	"github.com/abrooka/tome/internal/worktree"
)

// Restore writes one path from ref's snapshot back into the work tree and
// refreshes its work index entry. A file whose current bytes differ from the
// snapshot is only replaced when force is set.
func (r *Repo) Restore(ctx context.Context, ref, filePath string, force bool) error {
	if err := r.resumeCheckout(ctx); err != nil {
		return err
	}
	commitHash, entries, err := r.manifestAt(ctx, ref)
	if err != nil {
		return err
	}

	want := path.Clean(filepath.ToSlash(filePath))
	for _, e := range entries {
		if e.Path != want {
			continue
		}
		abs := r.absPath(e.Path)

		same := false
		info, statErr := os.Stat(abs)
		switch {
		case statErr == nil && info.IsDir():
			return fmt.Errorf("%q is a directory in the work tree", filePath)
		case statErr == nil:
			sum, _, err := hash.File(abs)
			if err != nil {
				return err
			}
			same = sum == e.FileHash
			if !same && !force {
				return fmt.Errorf("%q has local changes; use --force to overwrite", filePath)
			}
		case !errors.Is(statErr, fs.ErrNotExist):
			return statErr
		}

		if !same {
			if fsinfo.Locked(abs) {
				return fmt.Errorf("close %s before restoring it", filePath)
			}
			tmp := filepath.Join(filepath.Dir(abs), ".tome-restore-"+newCheckoutID())
			if err := r.materialize(ctx, e, abs, tmp); err != nil {
				return err
			}
		}

		stat, err := fsinfo.Stat(abs)
		if err != nil {
			return err
		}
		return db.UpdateWorkIndex(ctx, r.meta, []db.WorkIndexEntry{{
			Path:        e.Path,
			PathFold:    worktree.FoldPath(e.Path),
			Size:        stat.Size,
			MTimeNS:     stat.MTimeNS,
			CTimeNS:     stat.CTimeNS,
			FileID:      stat.FileID,
			Mode:        e.Mode,
			FileHash:    e.FileHash,
			IndexedAtNS: time.Now().UnixNano(),
		}}, nil)
	}
	return fmt.Errorf("%q is not in commit %s", filePath, commitHash)
}

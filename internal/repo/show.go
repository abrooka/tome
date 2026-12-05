package repo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"

	"github.com/abrooka/tome/internal/db"
)

// Show writes one path as recorded by ref, a branch name or commit hash
// prefix, without touching the work tree. Content is read through the object
// cache and its hash is verified while streaming.
func (r *Repo) Show(ctx context.Context, ref, filePath string, w io.Writer) error {
	hash, err := r.resolveCommit(ctx, ref)
	if err != nil {
		return err
	}
	commit, err := db.GetCommit(ctx, r.repoDB, hash)
	if errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("commit %s is missing from this working copy", hash)
	}
	if err != nil {
		return err
	}
	entries, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return err
	}

	want := path.Clean(filepath.ToSlash(filePath))
	for _, e := range entries {
		if e.Path != want {
			continue
		}
		_, err := r.copyContent(ctx, e, w)
		return err
	}
	return fmt.Errorf("%q is not in commit %s", filePath, hash)
}

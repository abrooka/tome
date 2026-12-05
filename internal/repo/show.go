package repo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
)

// ManifestFile is one path recorded in a commit snapshot.
type ManifestFile struct {
	Path string
	Size int64
}

// manifestAt resolves ref, a branch name or commit hash prefix, and returns the
// commit hash with its manifest entries. In server mode a ref that is missing
// locally is fetched from the server first.
func (r *Repo) manifestAt(ctx context.Context, ref string) (string, []db.ManifestEntry, error) {
	hash, err := r.resolveCommit(ctx, ref)
	if err != nil && r.Config.Mode == config.ModeServer {
		if fetchErr := r.fetchForLookup(ctx, ref); fetchErr == nil {
			hash, err = r.resolveCommit(ctx, ref)
		}
	}
	if err != nil {
		return "", nil, err
	}
	commit, err := db.GetCommit(ctx, r.repoDB, hash)
	if errors.Is(err, db.ErrNotFound) {
		return "", nil, fmt.Errorf("commit %s is missing from this working copy", hash)
	}
	if err != nil {
		return "", nil, err
	}
	entries, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return "", nil, err
	}
	return hash, entries, nil
}

// ListFiles returns the paths a commit snapshot records, sorted by path.
func (r *Repo) ListFiles(ctx context.Context, ref string) ([]ManifestFile, error) {
	_, entries, err := r.manifestAt(ctx, ref)
	if err != nil {
		return nil, err
	}
	files := make([]ManifestFile, len(entries))
	for i, e := range entries {
		files[i] = ManifestFile{Path: e.Path, Size: e.Size}
	}
	return files, nil
}

// Show writes one path as recorded by ref, a branch name or commit hash
// prefix, without touching the work tree. Content is read through the object
// cache and its hash is verified while streaming.
func (r *Repo) Show(ctx context.Context, ref, filePath string, w io.Writer) error {
	hash, entries, err := r.manifestAt(ctx, ref)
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

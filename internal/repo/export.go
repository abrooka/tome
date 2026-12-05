package repo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/abrooka/tome/internal/db"
)

var ErrExportDirNotEmpty = errors.New("export directory is not empty")

type ExportOptions struct {
	Force bool
}

// Export materializes a branch or commit into a plain directory.
func (r *Repo) Export(ctx context.Context, target, dir string, opts ExportOptions) (int, error) {
	commitHash, err := r.resolveCommit(ctx, target)
	if err != nil {
		return 0, err
	}
	commit, err := db.GetCommit(ctx, r.repoDB, commitHash)
	if errors.Is(err, db.ErrNotFound) {
		return 0, fmt.Errorf("commit %s is missing", commitHash)
	}
	if err != nil {
		return 0, err
	}
	entries, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return 0, err
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return 0, err
	}
	info, err := os.Stat(absDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(absDir, 0o755); err != nil {
			return 0, err
		}
	case err != nil:
		return 0, err
	case !info.IsDir():
		return 0, fmt.Errorf("%s is not a directory", absDir)
	default:
		names, err := os.ReadDir(absDir)
		if err != nil {
			return 0, err
		}
		if len(names) > 0 && !opts.Force {
			return 0, ErrExportDirNotEmpty
		}
	}

	count := 0
	exportID := newCheckoutID()
	for _, e := range entries {
		abs := filepath.Join(absDir, filepath.FromSlash(e.Path))
		if err := r.materialize(ctx, e, abs, checkoutTempPath(abs, "export-"+exportID, int64(count))); err != nil {
			return count, fmt.Errorf("%s: %w", e.Path, err)
		}
		count++
	}
	return count, nil
}

// resolveCommit accepts a branch name or a commit hash prefix.
func (r *Repo) resolveCommit(ctx context.Context, target string) (string, error) {
	ref, err := db.GetRef(ctx, r.repoDB, target)
	if err == nil {
		return ref.CommitHash, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return "", err
	}
	if !validCommitPrefix(target) {
		return "", fmt.Errorf("unknown commit %q", target)
	}
	hash, err := db.FindCommitByPrefix(ctx, r.repoDB, strings.ToLower(target))
	switch {
	case errors.Is(err, db.ErrNotFound):
		return "", fmt.Errorf("unknown commit %q", target)
	case errors.Is(err, db.ErrAmbiguousCommit):
		return "", fmt.Errorf("commit prefix %q is ambiguous", target)
	case err != nil:
		return "", err
	}
	return hash, nil
}

func validCommitPrefix(s string) bool {
	if len(s) < 4 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return false
		}
	}
	return true
}

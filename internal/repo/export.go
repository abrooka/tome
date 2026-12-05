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
	// Clean removes everything in the target that the snapshot does not
	// contain. It implies Force.
	Clean bool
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
		if len(names) > 0 && !opts.Force && !opts.Clean {
			return 0, ErrExportDirNotEmpty
		}
	}

	if opts.Clean {
		if err := cleanExportDir(absDir, entries); err != nil {
			return 0, err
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

// cleanExportDir removes everything under dir that the manifest does not
// contain, including directories that hold no exported file.
func cleanExportDir(dir string, entries []db.ManifestEntry) error {
	keep := make(map[string]bool, len(entries))
	needed := make(map[string]bool)
	for _, e := range entries {
		rel := filepath.FromSlash(e.Path)
		keep[filepath.Join(dir, rel)] = true
		for parent := filepath.Dir(rel); parent != "."; parent = filepath.Dir(parent) {
			needed[filepath.Join(dir, parent)] = true
		}
	}

	return filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		if entry.IsDir() {
			if needed[path] {
				return nil
			}
			if err := os.RemoveAll(path); err != nil {
				return err
			}
			return filepath.SkipDir
		}
		if keep[path] {
			return nil
		}
		return os.Remove(path)
	})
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
	upstream, uerr := db.GetUpstreamRef(ctx, r.repoDB, target)
	if uerr == nil {
		return upstream.CommitHash, nil
	}
	if !errors.Is(uerr, db.ErrNotFound) {
		return "", uerr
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

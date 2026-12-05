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
	"github.com/abrooka/tome/internal/fsinfo"
	"github.com/abrooka/tome/internal/hash"
)

var ErrExportDirNotEmpty = errors.New("export directory is not empty")

type ExportOptions struct {
	Force bool
	// Clean removes everything in the target that the snapshot does not
	// contain. It implies Force.
	Clean bool
}

// ExportPlan reports what an export would write. Files is the number of
// snapshot entries that would be written, Unchanged those already matching,
// Removed the extra files --clean would delete, and Blocked is set when the
// directory is not empty and neither force nor clean is given.
type ExportPlan struct {
	CommitHash string
	Files      int
	Unchanged  int
	Removed    int
	Blocked    bool
}

// exportEntries resolves target and returns its manifest entries.
func (r *Repo) exportEntries(ctx context.Context, target string) (string, []db.ManifestEntry, error) {
	commitHash, err := r.resolveCommit(ctx, target)
	if err != nil {
		return "", nil, err
	}
	commit, err := db.GetCommit(ctx, r.repoDB, commitHash)
	if errors.Is(err, db.ErrNotFound) {
		return "", nil, fmt.Errorf("commit %s is missing", commitHash)
	}
	if err != nil {
		return "", nil, err
	}
	entries, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return "", nil, err
	}
	return commitHash, entries, nil
}

// Export materializes a branch or commit into a plain directory.
func (r *Repo) Export(ctx context.Context, target, dir string, opts ExportOptions) (int, error) {
	_, entries, err := r.exportEntries(ctx, target)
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

	for _, e := range entries {
		abs := filepath.Join(absDir, filepath.FromSlash(e.Path))
		if fsinfo.Locked(abs) {
			return 0, fmt.Errorf("close %s before exporting it", e.Path)
		}
	}

	if opts.Clean {
		_, locked, err := exportExtras(absDir, entries)
		if err != nil {
			return 0, err
		}
		if locked != "" {
			return 0, fmt.Errorf("close %s before exporting it", locked)
		}
		if err := cleanExportDir(absDir, entries); err != nil {
			return 0, err
		}
	}

	count := 0
	exportID := newCheckoutID()
	progress := newProgressTracker(r.Progress, len(entries))
	for _, e := range entries {
		abs := filepath.Join(absDir, filepath.FromSlash(e.Path))
		if err := r.materialize(ctx, e, abs, checkoutTempPath(abs, "export-"+exportID, int64(count)), progress); err != nil {
			return count, fmt.Errorf("%s: %w", e.Path, err)
		}
		progress.done(e.Path)
		count++
	}
	return count, nil
}

// ExportDryRun classifies the snapshot entries against dir without creating,
// writing or removing anything.
func (r *Repo) ExportDryRun(ctx context.Context, target, dir string, opts ExportOptions) (ExportPlan, error) {
	commitHash, entries, err := r.exportEntries(ctx, target)
	if err != nil {
		return ExportPlan{}, err
	}
	plan := ExportPlan{CommitHash: commitHash}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return ExportPlan{}, err
	}
	info, err := os.Stat(absDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		plan.Files = len(entries)
		return plan, nil
	case err != nil:
		return ExportPlan{}, err
	case !info.IsDir():
		return ExportPlan{}, fmt.Errorf("%s is not a directory", absDir)
	}

	names, err := os.ReadDir(absDir)
	if err != nil {
		return ExportPlan{}, err
	}
	plan.Blocked = len(names) > 0 && !opts.Force && !opts.Clean

	for _, e := range entries {
		abs := filepath.Join(absDir, filepath.FromSlash(e.Path))
		info, err := os.Stat(abs)
		write := false
		switch {
		case errors.Is(err, fs.ErrNotExist):
			write = true
		case err != nil:
			return ExportPlan{}, err
		case info.IsDir():
			return ExportPlan{}, fmt.Errorf("%q is a directory in the export directory", e.Path)
		default:
			sum, _, err := hash.File(abs)
			if err != nil {
				return ExportPlan{}, err
			}
			if sum == e.FileHash {
				plan.Unchanged++
			} else {
				write = true
			}
		}
		if write {
			plan.Files++
		}
		if !plan.Blocked && fsinfo.Locked(abs) {
			return ExportPlan{}, fmt.Errorf("close %s before exporting it", e.Path)
		}
	}

	if opts.Clean {
		removed, locked, err := exportExtras(absDir, entries)
		if err != nil {
			return ExportPlan{}, err
		}
		if locked != "" {
			return ExportPlan{}, fmt.Errorf("close %s before exporting it", locked)
		}
		plan.Removed = removed
	}
	return plan, nil
}

// exportExtras counts files below dir that the manifest does not contain and
// reports the first locked one.
func exportExtras(dir string, entries []db.ManifestEntry) (int, string, error) {
	keep := make(map[string]bool, len(entries))
	for _, e := range entries {
		keep[e.Path] = true
	}
	count := 0
	locked := ""
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if keep[filepath.ToSlash(rel)] {
			return nil
		}
		count++
		if locked == "" && fsinfo.Locked(p) {
			locked = filepath.ToSlash(rel)
		}
		return nil
	})
	return count, locked, err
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

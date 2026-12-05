package repo

import (
	"context"
	"sort"

	"github.com/abrooka/tome/internal/db"
)

// DiffEntry is one path that differs between two snapshots.
type DiffEntry struct {
	Path    string
	Kind    ChangeKind
	OldSize int64
	NewSize int64
}

type diffFile struct {
	hash string
	mode uint32
	size int64
}

// Diff compares the work tree with ref, or two snapshots when right is not
// empty. A ref is a branch name or commit hash prefix.
func (r *Repo) Diff(ctx context.Context, left, right string) ([]DiffEntry, error) {
	var from, to map[string]diffFile
	if right == "" {
		entries, err := r.snapshot(ctx, false)
		if err != nil {
			return nil, err
		}
		_, manifest, err := r.manifestAt(ctx, left)
		if err != nil {
			return nil, err
		}
		from = manifestFiles(manifest)
		to = make(map[string]diffFile, len(entries))
		for _, e := range entries {
			to[e.Path] = diffFile{hash: e.File, mode: e.Mode, size: e.Size}
		}
	} else {
		_, leftManifest, err := r.manifestAt(ctx, left)
		if err != nil {
			return nil, err
		}
		_, rightManifest, err := r.manifestAt(ctx, right)
		if err != nil {
			return nil, err
		}
		from = manifestFiles(leftManifest)
		to = manifestFiles(rightManifest)
	}

	var out []DiffEntry
	for path, f := range from {
		next, ok := to[path]
		switch {
		case !ok:
			out = append(out, DiffEntry{Path: path, Kind: ChangeDeleted, OldSize: f.size})
		case f.hash != next.hash || f.mode != next.mode:
			out = append(out, DiffEntry{
				Path: path, Kind: ChangeModified, OldSize: f.size, NewSize: next.size,
			})
		}
	}
	for path, next := range to {
		if _, ok := from[path]; !ok {
			out = append(out, DiffEntry{Path: path, Kind: ChangeAdded, NewSize: next.size})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func manifestFiles(entries []db.ManifestEntry) map[string]diffFile {
	files := make(map[string]diffFile, len(entries))
	for _, e := range entries {
		files[e.Path] = diffFile{hash: e.FileHash, mode: e.Mode, size: e.Size}
	}
	return files
}

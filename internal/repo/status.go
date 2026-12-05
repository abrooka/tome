package repo

import (
	"context"
	"sort"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/meta"
)

type ChangeKind string

const (
	ChangeAdded    ChangeKind = "added"
	ChangeModified ChangeKind = "modified"
	ChangeDeleted  ChangeKind = "deleted"
)

type Change struct {
	Path string
	Kind ChangeKind
}

type StatusOptions struct {
	Deep bool
}

// Status compares the work tree with the HEAD manifest and refreshes the stat
// index for files it examined.
func (r *Repo) Status(ctx context.Context, opts StatusOptions) ([]Change, error) {
	entries, err := r.snapshot(ctx, opts.Deep)
	if err != nil {
		return nil, err
	}
	head, err := r.headEntries(ctx)
	if err != nil {
		return nil, err
	}
	return diffEntries(entries, head), nil
}

// diffEntries compares snapshot entries with a manifest, ignoring mtimes.
func diffEntries(entries []meta.Entry, want map[string]db.ManifestEntry) []Change {
	seen := make(map[string]bool, len(entries))
	var changes []Change
	for _, e := range entries {
		seen[e.Path] = true
		wantEntry, tracked := want[e.Path]
		switch {
		case !tracked:
			changes = append(changes, Change{Path: e.Path, Kind: ChangeAdded})
		case wantEntry.FileHash != e.File || wantEntry.Mode != e.Mode:
			changes = append(changes, Change{Path: e.Path, Kind: ChangeModified})
		}
	}
	for path := range want {
		if !seen[path] {
			changes = append(changes, Change{Path: path, Kind: ChangeDeleted})
		}
	}

	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes
}

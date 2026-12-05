package repo

import (
	"context"
	"sort"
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

	seen := make(map[string]bool, len(entries))
	var changes []Change
	for _, e := range entries {
		seen[e.Path] = true
		headEntry, tracked := head[e.Path]
		switch {
		case !tracked:
			changes = append(changes, Change{Path: e.Path, Kind: ChangeAdded})
		case headEntry.FileHash != e.File || headEntry.Mode != e.Mode:
			changes = append(changes, Change{Path: e.Path, Kind: ChangeModified})
		}
	}
	for path := range head {
		if !seen[path] {
			changes = append(changes, Change{Path: path, Kind: ChangeDeleted})
		}
	}

	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

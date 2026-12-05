package repo

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/fsinfo"
	"github.com/abrooka/tome/internal/hash"
	"github.com/abrooka/tome/internal/worktree"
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
	files, err := worktree.Scan(r.Worktree)
	if err != nil {
		return nil, err
	}
	cached, err := db.LoadWorkIndex(ctx, r.meta)
	if err != nil {
		return nil, err
	}
	head, err := r.headEntries(ctx)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(files))
	var upserts []db.WorkIndexEntry
	var changes []Change

	for _, f := range files {
		seen[f.Path] = true
		entry, cachedOK := cached[f.Path]

		fileHash := entry.FileHash
		mode := f.Mode
		if r.needsHash(entry, cachedOK, f, opts.Deep) {
			sum, info, err := hashStable(filepath.Join(r.Worktree, filepath.FromSlash(f.Path)))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", f.Path, err)
			}
			fileHash = sum
			mode = info.Mode
			if runtime.GOOS == "windows" {
				mode = worktree.NormalizeMode(mode)
			}
			upserts = append(upserts, db.WorkIndexEntry{
				Path:        f.Path,
				PathFold:    f.PathFold,
				Size:        info.Size,
				MTimeNS:     info.MTimeNS,
				CTimeNS:     info.CTimeNS,
				FileID:      info.FileID,
				Mode:        mode,
				FileHash:    sum,
				IndexedAtNS: time.Now().UnixNano(),
			})
		} else if entry.Mode != f.Mode {
			entry.Mode = f.Mode
			upserts = append(upserts, entry)
			mode = f.Mode
		}

		headEntry, tracked := head[f.Path]
		switch {
		case !tracked:
			changes = append(changes, Change{Path: f.Path, Kind: ChangeAdded})
		case headEntry.FileHash != fileHash || headEntry.Mode != mode:
			changes = append(changes, Change{Path: f.Path, Kind: ChangeModified})
		}
	}

	for path := range head {
		if !seen[path] {
			changes = append(changes, Change{Path: path, Kind: ChangeDeleted})
		}
	}

	var stale []string
	for path := range cached {
		if !seen[path] {
			stale = append(stale, path)
		}
	}

	if err := db.UpdateWorkIndex(ctx, r.meta, upserts, stale); err != nil {
		return nil, err
	}

	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

func (r *Repo) needsHash(entry db.WorkIndexEntry, cachedOK bool, f worktree.File, deep bool) bool {
	if deep || r.Config.Index.Mode == config.IndexStrict {
		return true
	}
	if !cachedOK {
		return true
	}
	if f.CTimeNS == 0 || f.FileID == "" {
		return true
	}
	if entry.MTimeNS >= entry.IndexedAtNS {
		return true
	}
	if r.Config.Index.Mode == config.IndexFast {
		return entry.Size != f.Size || entry.MTimeNS != f.MTimeNS
	}
	return entry.Size != f.Size ||
		entry.MTimeNS != f.MTimeNS ||
		entry.CTimeNS != f.CTimeNS ||
		entry.FileID != f.FileID
}

// hashStable hashes a file and re-checks its signature, retrying if it changed
// during the read.
func hashStable(path string) (string, fsinfo.Info, error) {
	for i := 0; i < 3; i++ {
		before, err := fsinfo.Stat(path)
		if err != nil {
			return "", fsinfo.Info{}, err
		}
		sum, _, err := hash.File(path)
		if err != nil {
			return "", fsinfo.Info{}, err
		}
		after, err := fsinfo.Stat(path)
		if err != nil {
			return "", fsinfo.Info{}, err
		}
		if sameInfo(before, after) {
			return sum, after, nil
		}
	}
	return "", fsinfo.Info{}, errors.New("file kept changing while hashing")
}

func sameInfo(a, b fsinfo.Info) bool {
	return a.Size == b.Size &&
		a.MTimeNS == b.MTimeNS &&
		a.CTimeNS == b.CTimeNS &&
		a.FileID == b.FileID
}

func (r *Repo) headEntries(ctx context.Context) (map[string]db.ManifestEntry, error) {
	ref, err := db.GetRef(ctx, r.repoDB, BranchMain)
	if errors.Is(err, db.ErrNotFound) {
		return map[string]db.ManifestEntry{}, nil
	}
	if err != nil {
		return nil, err
	}

	commit, err := db.GetCommit(ctx, r.repoDB, ref.CommitHash)
	if errors.Is(err, db.ErrNotFound) {
		return nil, fmt.Errorf("branch %q points to missing commit %s", BranchMain, ref.CommitHash)
	}
	if err != nil {
		return nil, err
	}

	entries, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return nil, err
	}

	byPath := make(map[string]db.ManifestEntry, len(entries))
	for _, e := range entries {
		byPath[e.Path] = e
	}
	return byPath, nil
}

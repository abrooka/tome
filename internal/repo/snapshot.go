package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/fsinfo"
	"github.com/abrooka/tome/internal/hash"
	"github.com/abrooka/tome/internal/ignore"
	"github.com/abrooka/tome/internal/meta"
	"github.com/abrooka/tome/internal/worktree"
)

// snapshot hashes the work tree as needed, refreshes the stat index and
// returns the manifest entries for the current state.
func (r *Repo) snapshot(ctx context.Context, deep bool) ([]meta.Entry, error) {
	matcher, err := ignore.Load(filepath.Join(r.Worktree, ".tomeignore"))
	if err != nil {
		return nil, err
	}
	files, err := worktree.Scan(r.Worktree, matcher)
	if err != nil {
		return nil, err
	}
	cached, err := db.LoadWorkIndex(ctx, r.meta)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(files))
	entries := make([]meta.Entry, 0, len(files))
	var upserts []db.WorkIndexEntry

	hashes := 0
	for _, f := range files {
		entry, cachedOK := cached[f.Path]
		if r.needsHash(entry, cachedOK, f, deep) {
			hashes++
		}
	}
	scan := newProgressTracker(r.ScanProgress, hashes)

	for _, f := range files {
		seen[f.Path] = true
		entry, cachedOK := cached[f.Path]

		fileHash := entry.FileHash
		size := f.Size
		mtimeNS := f.MTimeNS
		mode := f.Mode

		if r.needsHash(entry, cachedOK, f, deep) {
			sum, info, err := hashStable(filepath.Join(r.Worktree, filepath.FromSlash(f.Path)), scan)
			if err != nil {
				return nil, err
			}
			fileHash = sum
			size = info.Size
			mtimeNS = info.MTimeNS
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
			scan.done(f.Path)
		} else if entry.Mode != f.Mode {
			entry.Mode = f.Mode
			upserts = append(upserts, entry)
			mode = f.Mode
		}

		entries = append(entries, meta.Entry{
			File:  fileHash,
			Mode:  mode,
			MTime: mtime(mtimeNS),
			Path:  f.Path,
			Size:  size,
		})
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
	return entries, nil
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
// during the read. Hashed bytes are reported through progress.
func hashStable(path string, progress *progressTracker) (string, fsinfo.Info, error) {
	for i := 0; i < 3; i++ {
		before, err := fsinfo.Stat(path)
		if err != nil {
			return "", fsinfo.Info{}, err
		}
		f, err := os.Open(path)
		if err != nil {
			return "", fsinfo.Info{}, err
		}
		sum, _, readErr := hash.Reader(progress.reader(f, path))
		closeErr := f.Close()
		if readErr != nil {
			return "", fsinfo.Info{}, readErr
		}
		if closeErr != nil {
			return "", fsinfo.Info{}, closeErr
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

func mtime(ns int64) *time.Time {
	if ns == 0 {
		return nil
	}
	t := time.Unix(0, ns).UTC()
	return &t
}

func (r *Repo) headEntries(ctx context.Context) (map[string]db.ManifestEntry, error) {
	ref, err := db.GetRef(ctx, r.repoDB, r.Config.Branch)
	if errors.Is(err, db.ErrNotFound) {
		return map[string]db.ManifestEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := r.commitEntries(ctx, ref.CommitHash)
	if err != nil {
		return nil, errors.New("branch " + r.Config.Branch + ": " + err.Error())
	}
	return entries, nil
}

func (r *Repo) commitEntries(ctx context.Context, commitHash string) (map[string]db.ManifestEntry, error) {
	commit, err := db.GetCommit(ctx, r.repoDB, commitHash)
	if errors.Is(err, db.ErrNotFound) {
		return nil, fmt.Errorf("commit %s is missing", commitHash)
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

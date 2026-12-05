package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/abrooka/tome/internal/chunker"
	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/fsinfo"
	"github.com/abrooka/tome/internal/worktree"
)

var (
	ErrAlreadyOnBranch = errors.New("already on that branch")
	ErrDirtyWorkTree   = errors.New("working tree has local changes")
)

type SwitchOptions struct {
	Force bool
}

// Switch changes the current branch and checks out its snapshot.
func (r *Repo) Switch(ctx context.Context, name string, opts SwitchOptions) error {
	if !config.ValidBranchName(name) {
		return fmt.Errorf("invalid branch name %q", name)
	}
	if name == r.Config.Branch {
		return ErrAlreadyOnBranch
	}

	ref, err := db.GetRef(ctx, r.repoDB, name)
	if errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("branch %q does not exist", name)
	}
	if err != nil {
		return err
	}
	commit, err := db.GetCommit(ctx, r.repoDB, ref.CommitHash)
	if errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("branch %q points to missing commit %s", name, ref.CommitHash)
	}
	if err != nil {
		return err
	}
	target, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		return err
	}

	if !opts.Force {
		changes, err := r.Status(ctx, StatusOptions{})
		if err != nil {
			return err
		}
		if len(changes) > 0 {
			return fmt.Errorf("%w: commit them or use --force", ErrDirtyWorkTree)
		}
	}

	current, err := r.headEntries(ctx)
	if err != nil {
		return err
	}

	if err := r.checkout(ctx, current, target); err != nil {
		return err
	}

	r.Config.Branch = name
	if err := config.Save(filepath.Join(r.Worktree, ".tome", "config.toml"), r.Config); err != nil {
		return err
	}
	return nil
}

func (r *Repo) checkout(ctx context.Context, current map[string]db.ManifestEntry, target []db.ManifestEntry) error {
	index, err := db.LoadWorkIndex(ctx, r.meta)
	if err != nil {
		return err
	}

	targetPaths := make(map[string]bool, len(target))
	var upserts []db.WorkIndexEntry
	for _, e := range target {
		targetPaths[e.Path] = true
		abs := r.absPath(e.Path)

		if entry, ok := index[e.Path]; ok && upToDate(entry, abs, e) {
			continue
		}
		if err := r.materialize(ctx, e, abs); err != nil {
			return fmt.Errorf("%s: %w", e.Path, err)
		}

		info, err := fsinfo.Stat(abs)
		if err != nil {
			return err
		}
		upserts = append(upserts, db.WorkIndexEntry{
			Path:        e.Path,
			PathFold:    worktree.FoldPath(e.Path),
			Size:        info.Size,
			MTimeNS:     info.MTimeNS,
			CTimeNS:     info.CTimeNS,
			FileID:      info.FileID,
			Mode:        e.Mode,
			FileHash:    e.FileHash,
			IndexedAtNS: time.Now().UnixNano(),
		})
	}

	var stale []string
	for path := range current {
		if targetPaths[path] {
			continue
		}
		if err := os.Remove(r.absPath(path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("delete %s: %w", path, err)
		}
		stale = append(stale, path)
	}

	return db.UpdateWorkIndex(ctx, r.meta, upserts, stale)
}

func upToDate(entry db.WorkIndexEntry, abs string, e db.ManifestEntry) bool {
	if entry.FileHash != e.FileHash || entry.MTimeNS != e.MTimeNS {
		return false
	}
	info, err := fsinfo.Stat(abs)
	if err != nil {
		return false
	}
	return info.CTimeNS != 0 && info.FileID != "" &&
		info.Size == entry.Size &&
		info.MTimeNS == entry.MTimeNS &&
		info.CTimeNS == entry.CTimeNS &&
		info.FileID == entry.FileID
}

func (r *Repo) materialize(ctx context.Context, e db.ManifestEntry, abs string) error {
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".tome-checkout-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	written, err := r.copyContent(ctx, e, tmp)
	if err != nil {
		_ = tmp.Close()
		return err
	}
	if written != e.Size {
		_ = tmp.Close()
		return fmt.Errorf("wrote %d bytes, want %d", written, e.Size)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	if err := os.Chmod(tmpName, os.FileMode(e.Mode)); err != nil {
		return err
	}
	if e.MTimeNS != 0 {
		mtime := time.Unix(0, e.MTimeNS)
		if err := os.Chtimes(tmpName, mtime, mtime); err != nil {
			return err
		}
	}
	return os.Rename(tmpName, abs)
}

// copyContent writes the file bytes and verifies the whole-file hash.
func (r *Repo) copyContent(ctx context.Context, e db.ManifestEntry, dst io.Writer) (int64, error) {
	record, err := db.GetFile(ctx, r.repoDB, e.FileHash)
	if errors.Is(err, db.ErrNotFound) {
		return 0, fmt.Errorf("missing file metadata for %s", e.FileHash)
	}
	if err != nil {
		return 0, err
	}

	h := sha256.New()
	out := io.MultiWriter(dst, h)
	var n int64
	switch record.Layout {
	case "whole":
		rc, err := r.store.Get(ctx, objectKey(e.FileHash))
		if err != nil {
			return 0, err
		}
		n, err = io.Copy(out, rc)
		closeErr := rc.Close()
		if err != nil {
			return 0, err
		}
		if closeErr != nil {
			return 0, closeErr
		}
	case "chunked":
		chunks := make([]chunker.Chunk, len(record.Chunks))
		for i, c := range record.Chunks {
			chunks[i] = chunker.Chunk{Hash: c.Hash, Size: c.Size}
		}
		n, err = chunker.Assemble(out, chunks, func(sum string) (io.ReadCloser, error) {
			return r.store.Get(ctx, objectKey(sum))
		})
		if err != nil {
			return 0, err
		}
	default:
		return 0, fmt.Errorf("unknown file layout %q", record.Layout)
	}

	if got := hex.EncodeToString(h.Sum(nil)); got != e.FileHash {
		return 0, fmt.Errorf("content hash %s, want %s", got, e.FileHash)
	}
	return n, nil
}

func (r *Repo) absPath(rel string) string {
	return filepath.Join(r.Worktree, filepath.FromSlash(rel))
}

package repo

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/storage/folder"
)

// MigrateResult reports what MigrateRemote copied.
type MigrateResult struct {
	Copied         int
	Skipped        int
	Bytes          int64
	MetadataCopied bool
}

// MigratePlan reports what a migration would copy.
type MigratePlan struct {
	Destination string
	Objects     int
	Present     int
	Bytes       int64
	Metadata    bool
}

// MigrateDryRun reports the objects a migration would copy and the objects the
// destination already holds, without writing anything or moving the config.
func (r *Repo) MigrateDryRun(ctx context.Context, dest string) (MigratePlan, error) {
	var plan MigratePlan
	if r.Config.Mode != config.ModeLocal {
		return plan, errors.New("remote migrate requires local mode")
	}
	abs, err := r.migrateDestination(dest)
	if err != nil {
		return plan, err
	}
	plan.Destination = abs

	destDBPath := filepath.Join(abs, "_meta", "repo.db")
	if _, err := os.Stat(abs); err == nil {
		if err := checkDestination(ctx, abs, destDBPath, r.repoDB); err != nil {
			return plan, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return plan, err
	}
	if _, err := os.Stat(destDBPath); errors.Is(err, fs.ErrNotExist) {
		plan.Metadata = true
	} else if err != nil {
		return plan, err
	}

	objects, err := r.store.List(ctx, "objects/")
	if err != nil {
		return plan, err
	}
	for _, info := range objects {
		if _, ok := objectSum(info.Key); !ok {
			continue
		}
		existing, err := os.Stat(filepath.Join(abs, filepath.FromSlash(info.Key)))
		if err == nil {
			if existing.Size() != info.Size {
				return plan, fmt.Errorf("%s: existing object has size %d, want %d", info.Key, existing.Size(), info.Size)
			}
			plan.Present++
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return plan, err
		}
		plan.Objects++
		plan.Bytes += info.Size
	}
	return plan, nil
}

// MigrateRemote copies every object and the repository metadata to a new local
// remote, verifies object hashes, and points the working copy at it. The old
// remote is left untouched.
func (r *Repo) MigrateRemote(ctx context.Context, dest string) (MigrateResult, error) {
	var result MigrateResult
	if r.Config.Mode != config.ModeLocal {
		return result, errors.New("remote migrate requires local mode")
	}
	abs, err := r.migrateDestination(dest)
	if err != nil {
		return result, err
	}

	if err := os.MkdirAll(abs, 0o755); err != nil {
		return result, err
	}
	destDBPath := filepath.Join(abs, "_meta", "repo.db")
	if err := checkDestination(ctx, abs, destDBPath, r.repoDB); err != nil {
		return result, err
	}

	dstStore, err := folder.New(abs)
	if err != nil {
		return result, err
	}
	objects, err := r.store.List(ctx, "objects/")
	if err != nil {
		return result, err
	}
	total := 0
	for _, info := range objects {
		if _, ok := objectSum(info.Key); ok {
			total++
		}
	}
	progress := newMigrateTracker(r.MigrateProgress, total)
	for _, info := range objects {
		sum, ok := objectSum(info.Key)
		if !ok {
			continue
		}
		copied, err := copyObject(ctx, r.store, dstStore, info.Key, sum, info.Size)
		if err != nil {
			return result, fmt.Errorf("%s: %w", info.Key, err)
		}
		if copied {
			result.Copied++
			result.Bytes += info.Size
			progress.done(sum, info.Size)
		} else {
			result.Skipped++
			progress.done(sum, 0)
		}
	}

	if _, err := os.Stat(destDBPath); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(destDBPath), 0o755); err != nil {
			return result, err
		}
		tmpPath := destDBPath + ".tmp"
		_ = os.Remove(tmpPath)
		if _, err := r.repoDB.ExecContext(ctx, "VACUUM INTO ?", tmpPath); err != nil {
			return result, fmt.Errorf("copy metadata: %w", err)
		}
		if err := os.Rename(tmpPath, destDBPath); err != nil {
			return result, fmt.Errorf("copy metadata: %w", err)
		}
		result.MetadataCopied = true
	} else if err != nil {
		return result, err
	}

	destDB, err := openDB(destDBPath)
	if err != nil {
		return result, fmt.Errorf("open copied metadata: %w", err)
	}
	if err := sameRepo(ctx, r.repoDB, destDB); err != nil {
		_ = destDB.Close()
		return result, err
	}

	cfg := *r.Config
	cfg.Remote.Path = abs
	configPath := filepath.Join(r.Worktree, ".tome", "config.toml")
	if err := config.Save(configPath, &cfg); err != nil {
		_ = destDB.Close()
		return result, err
	}

	_ = r.repoDB.Close()
	r.repoDB = destDB
	r.store = dstStore
	r.Config.Remote.Path = abs
	return result, nil
}

// migrateDestination resolves dest and rejects paths that would overwrite the
// current remote or nest inside the work tree.
func (r *Repo) migrateDestination(dest string) (string, error) {
	src := r.RemotePath()
	abs, err := filepath.Abs(dest)
	if err != nil {
		return "", err
	}
	switch {
	case samePath(abs, src):
		return "", errors.New("destination is the current remote")
	case insidePath(r.Worktree, abs):
		return "", errors.New("destination must be outside the work tree")
	case insidePath(abs, src):
		return "", errors.New("destination contains the current remote")
	case insidePath(src, abs):
		return "", errors.New("destination must not be inside the current remote")
	}
	return abs, nil
}

// checkDestination rejects a directory that is neither empty nor a partial
// copy of the same repository.
func checkDestination(ctx context.Context, dir, dbPath string, src *sql.DB) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	haveDB := false
	for _, entry := range entries {
		switch entry.Name() {
		case "_meta":
			haveDB = true
		case "objects":
		default:
			return fmt.Errorf("destination directory is not empty: %s", dir)
		}
	}

	if _, err := os.Stat(dbPath); err == nil {
		dst, err := openDB(dbPath)
		if err != nil {
			return fmt.Errorf("destination metadata: %w", err)
		}
		defer func() { _ = dst.Close() }()
		return sameRepo(ctx, src, dst)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if haveDB {
		names, err := os.ReadDir(filepath.Join(dir, "_meta"))
		if err != nil {
			return err
		}
		for _, name := range names {
			if !strings.HasPrefix(name.Name(), "repo.db.") {
				return fmt.Errorf("destination has unexpected metadata: %s", filepath.Join(dir, "_meta", name.Name()))
			}
		}
	}
	return nil
}

func sameRepo(ctx context.Context, a, b *sql.DB) error {
	idA, err := repoID(ctx, a)
	if err != nil {
		return err
	}
	idB, err := repoID(ctx, b)
	if err != nil {
		return err
	}
	if idA != idB {
		return fmt.Errorf("destination belongs to repository %s, want %s", idB, idA)
	}
	return nil
}

func repoID(ctx context.Context, d *sql.DB) (string, error) {
	var id string
	if err := d.QueryRowContext(ctx, "SELECT repo_id FROM repo WHERE id = 1").Scan(&id); err != nil {
		return "", err
	}
	return id, nil
}

func copyObject(ctx context.Context, src, dst storage.Store, key, sum string, size int64) (bool, error) {
	if info, err := dst.Stat(ctx, key); err == nil {
		if info.Size != size {
			return false, fmt.Errorf("existing object has size %d, want %d", info.Size, size)
		}
		return false, verifyObject(ctx, dst, key, sum)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}

	rc, err := src.Get(ctx, key)
	if err != nil {
		return false, err
	}
	defer func() { _ = rc.Close() }()

	h := sha256.New()
	if err := dst.Put(ctx, key, io.TeeReader(rc, h), size); err != nil {
		return false, err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return false, fmt.Errorf("copied hash %s, want %s", got, sum)
	}
	return true, nil
}

func verifyObject(ctx context.Context, store storage.Store, key, sum string) error {
	rc, err := store.Get(ctx, key)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, rc); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return fmt.Errorf("existing object hash %s, want %s", got, sum)
	}
	return nil
}

// objectSum extracts the content hash from objects/<aa>/<sum>.
func objectSum(key string) (string, bool) {
	if path.Dir(path.Dir(key)) != "objects" {
		return "", false
	}
	sum := path.Base(key)
	if len(sum) != 64 {
		return "", false
	}
	for i := 0; i < len(sum); i++ {
		c := sum[i]
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return "", false
		}
	}
	return sum, true
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// insidePath reports whether child is strictly below parent.
func insidePath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

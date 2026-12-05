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
	"path/filepath"

	"github.com/abrooka/tome/internal/chunker"
	"github.com/abrooka/tome/internal/db"
)

// VerifyIssue describes one integrity problem.
type VerifyIssue struct {
	Object  string
	Path    string
	Problem string
}

func (i VerifyIssue) String() string {
	subject := i.Path
	if subject == "" {
		subject = i.Object
	}
	if subject == "" {
		return i.Problem
	}
	return subject + ": " + i.Problem
}

// VerifyReport summarizes object integrity checks.
type VerifyReport struct {
	Files   int
	Chunks  int
	Objects int
	Repairs int
	Issues  []VerifyIssue
}

// Verify checks stored objects against the file metadata and refs.
func (r *Repo) Verify(ctx context.Context) (VerifyReport, error) {
	var report VerifyReport

	files, err := db.ListFiles(ctx, r.repoDB)
	if err != nil {
		return report, err
	}
	known := make(map[string]db.FileRecord, len(files))
	for _, f := range files {
		known[f.Hash] = f
		report.Files++
		if err := r.verifyFile(ctx, &report, f); err != nil {
			return report, err
		}
	}

	if err := r.verifyRefs(ctx, &report, known); err != nil {
		return report, err
	}
	return report, nil
}

// VerifyLocal rehashes the objects in the local cache. With repair, a corrupt
// entry is evicted and downloaded again from the remote.
func (r *Repo) VerifyLocal(ctx context.Context, repair bool) (VerifyReport, error) {
	var report VerifyReport
	root := filepath.Join(r.Worktree, ".tome", "objects")
	buckets, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return report, nil
	}
	if err != nil {
		return report, err
	}

	for _, bucket := range buckets {
		if !bucket.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, bucket.Name()))
		if err != nil {
			return report, err
		}
		for _, entry := range files {
			sum := entry.Name()
			if entry.IsDir() || !validObjectName(sum) {
				continue
			}
			report.Objects++

			corrupt, problem, err := hashCachedObject(filepath.Join(root, bucket.Name(), sum), sum)
			if err == nil && !corrupt {
				continue
			}
			if !repair {
				report.Issues = append(report.Issues, VerifyIssue{Object: sum, Problem: problem})
				continue
			}

			r.evictFromCache(sum)
			if err := r.refetchObject(ctx, sum); err != nil {
				report.Issues = append(report.Issues, VerifyIssue{Object: sum, Problem: "repair failed: " + err.Error()})
				continue
			}
			report.Repairs++
		}
	}
	return report, nil
}

// hashCachedObject reports whether the file's contents do not match sum.
func hashCachedObject(path, sum string) (bool, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err.Error(), err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err.Error(), err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return true, "cached object hash " + got, nil
	}
	return false, "", nil
}

// refetchObject downloads an evicted object from the remote, re-verifying it
// and filling the cache.
func (r *Repo) refetchObject(ctx context.Context, sum string) error {
	rc, err := r.openObject(ctx, sum)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, readErr := io.Copy(h, rc)
	closeErr := rc.Close()
	if readErr != nil {
		r.evictFromCache(sum)
		return readErr
	}
	if closeErr != nil {
		r.evictFromCache(sum)
		return closeErr
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		r.evictFromCache(sum)
		return fmt.Errorf("remote object hash %s", got)
	}
	return nil
}

func validObjectName(name string) bool {
	if len(name) != 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return false
		}
	}
	return true
}

func (r *Repo) verifyFile(ctx context.Context, report *VerifyReport, f db.FileRecord) error {
	switch f.Layout {
	case "whole":
		rc, err := r.store.Get(ctx, objectKey(f.Hash))
		if err != nil {
			report.Issues = append(report.Issues, VerifyIssue{Object: f.Hash, Problem: err.Error()})
			return nil
		}
		h := sha256.New()
		n, readErr := io.Copy(h, rc)
		closeErr := rc.Close()
		if readErr != nil {
			report.Issues = append(report.Issues, VerifyIssue{Object: f.Hash, Problem: readErr.Error()})
			return nil
		}
		if closeErr != nil {
			report.Issues = append(report.Issues, VerifyIssue{Object: f.Hash, Problem: closeErr.Error()})
			return nil
		}
		if n != f.Size {
			report.Issues = append(report.Issues, VerifyIssue{Object: f.Hash, Problem: "size mismatch"})
			return nil
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != f.Hash {
			report.Issues = append(report.Issues, VerifyIssue{Object: f.Hash, Problem: "hash mismatch"})
		}

	case "chunked":
		chunks, err := db.ListFileChunks(ctx, r.repoDB, f.Hash)
		if err != nil {
			return err
		}
		report.Chunks += len(chunks)
		parts := make([]chunker.Chunk, len(chunks))
		for i, c := range chunks {
			parts[i] = chunker.Chunk{Hash: c.Hash, Size: c.Size}
		}
		h := sha256.New()
		total, err := chunker.Assemble(io.MultiWriter(io.Discard, h), parts, func(sum string) (io.ReadCloser, error) {
			return r.store.Get(ctx, objectKey(sum))
		})
		if err != nil {
			report.Issues = append(report.Issues, VerifyIssue{Object: f.Hash, Problem: err.Error()})
			return nil
		}
		if total != f.Size {
			report.Issues = append(report.Issues, VerifyIssue{Object: f.Hash, Problem: "size mismatch"})
			return nil
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != f.Hash {
			report.Issues = append(report.Issues, VerifyIssue{Object: f.Hash, Problem: "hash mismatch"})
		}

	default:
		report.Issues = append(report.Issues, VerifyIssue{Object: f.Hash, Problem: "unknown layout " + f.Layout})
	}
	return nil
}

func (r *Repo) verifyRefs(ctx context.Context, report *VerifyReport, known map[string]db.FileRecord) error {
	refs, err := db.ListRefs(ctx, r.repoDB)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		commit, err := db.GetCommit(ctx, r.repoDB, ref.CommitHash)
		if errors.Is(err, db.ErrNotFound) {
			report.Issues = append(report.Issues, VerifyIssue{
				Object:  ref.CommitHash,
				Problem: "branch " + ref.Name + " points to a missing commit",
			})
			continue
		}
		if err != nil {
			return err
		}

		var count int64
		err = r.repoDB.QueryRowContext(ctx,
			`SELECT entry_count FROM manifests WHERE hash = ?`, commit.ManifestHash).Scan(&count)
		if errors.Is(err, sql.ErrNoRows) {
			report.Issues = append(report.Issues, VerifyIssue{
				Object:  commit.ManifestHash,
				Problem: "branch " + ref.Name + " points to a missing manifest",
			})
			continue
		}
		if err != nil {
			return err
		}

		entries, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
		if err != nil {
			return err
		}
		if int64(len(entries)) != count {
			report.Issues = append(report.Issues, VerifyIssue{
				Object:  commit.ManifestHash,
				Problem: "manifest entry count mismatch",
			})
		}
		for _, e := range entries {
			f, ok := known[e.FileHash]
			if !ok {
				report.Issues = append(report.Issues, VerifyIssue{
					Path:    e.Path,
					Problem: "file metadata missing for " + e.FileHash,
				})
				continue
			}
			if f.Size != e.Size {
				report.Issues = append(report.Issues, VerifyIssue{
					Path:    e.Path,
					Problem: "manifest size does not match file metadata",
				})
			}
		}
	}
	return nil
}

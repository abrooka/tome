// Package integrity verifies that stored objects match the repository
// metadata. It is shared by local verification and the server endpoint.
package integrity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"

	"github.com/abrooka/tome/internal/chunker"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/storage"
)

// Issue describes one integrity problem.
type Issue struct {
	Object  string `json:"object,omitempty"`
	Path    string `json:"path,omitempty"`
	Problem string `json:"problem"`
}

func (i Issue) String() string {
	subject := i.Path
	if subject == "" {
		subject = i.Object
	}
	if subject == "" {
		return i.Problem
	}
	return subject + ": " + i.Problem
}

// Report summarizes object integrity checks.
type Report struct {
	Files   int     `json:"files"`
	Chunks  int     `json:"chunks"`
	Objects int     `json:"objects"`
	Repairs int     `json:"-"`
	Issues  []Issue `json:"issues"`
}

// Verify rehashes every stored file and cross-checks refs, manifests and file
// metadata.
func Verify(ctx context.Context, d *sql.DB, store storage.Store) (Report, error) {
	var report Report

	files, err := db.ListFiles(ctx, d)
	if err != nil {
		return report, err
	}
	known := make(map[string]db.FileRecord, len(files))
	for _, f := range files {
		known[f.Hash] = f
		report.Files++
		if err := verifyFile(ctx, d, store, &report, f); err != nil {
			return report, err
		}
	}

	if err := verifyRefs(ctx, d, &report, known); err != nil {
		return report, err
	}
	return report, nil
}

func objectKey(hash string) string {
	return "objects/" + hash[:2] + "/" + hash
}

func verifyFile(ctx context.Context, d *sql.DB, store storage.Store, report *Report, f db.FileRecord) error {
	switch f.Layout {
	case "whole":
		rc, err := store.Get(ctx, objectKey(f.Hash))
		if err != nil {
			report.Issues = append(report.Issues, Issue{Object: f.Hash, Problem: err.Error()})
			return nil
		}
		h := sha256.New()
		n, readErr := io.Copy(h, rc)
		closeErr := rc.Close()
		if readErr != nil {
			report.Issues = append(report.Issues, Issue{Object: f.Hash, Problem: readErr.Error()})
			return nil
		}
		if closeErr != nil {
			report.Issues = append(report.Issues, Issue{Object: f.Hash, Problem: closeErr.Error()})
			return nil
		}
		if n != f.Size {
			report.Issues = append(report.Issues, Issue{Object: f.Hash, Problem: "size mismatch"})
			return nil
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != f.Hash {
			report.Issues = append(report.Issues, Issue{Object: f.Hash, Problem: "hash mismatch"})
		}

	case "chunked":
		chunks, err := db.ListFileChunks(ctx, d, f.Hash)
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
			return store.Get(ctx, objectKey(sum))
		})
		if err != nil {
			report.Issues = append(report.Issues, Issue{Object: f.Hash, Problem: err.Error()})
			return nil
		}
		if total != f.Size {
			report.Issues = append(report.Issues, Issue{Object: f.Hash, Problem: "size mismatch"})
			return nil
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != f.Hash {
			report.Issues = append(report.Issues, Issue{Object: f.Hash, Problem: "hash mismatch"})
		}

	default:
		report.Issues = append(report.Issues, Issue{Object: f.Hash, Problem: "unknown layout " + f.Layout})
	}
	return nil
}

func verifyRefs(ctx context.Context, d *sql.DB, report *Report, known map[string]db.FileRecord) error {
	refs, err := db.ListRefs(ctx, d)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		commit, err := db.GetCommit(ctx, d, ref.CommitHash)
		if errors.Is(err, db.ErrNotFound) {
			report.Issues = append(report.Issues, Issue{
				Object:  ref.CommitHash,
				Problem: "branch " + ref.Name + " points to a missing commit",
			})
			continue
		}
		if err != nil {
			return err
		}

		var count int64
		err = d.QueryRowContext(ctx,
			`SELECT entry_count FROM manifests WHERE hash = ?`, commit.ManifestHash).Scan(&count)
		if errors.Is(err, sql.ErrNoRows) {
			report.Issues = append(report.Issues, Issue{
				Object:  commit.ManifestHash,
				Problem: "branch " + ref.Name + " points to a missing manifest",
			})
			continue
		}
		if err != nil {
			return err
		}

		entries, err := db.ListManifestEntries(ctx, d, commit.ManifestHash)
		if err != nil {
			return err
		}
		if int64(len(entries)) != count {
			report.Issues = append(report.Issues, Issue{
				Object:  commit.ManifestHash,
				Problem: "manifest entry count mismatch",
			})
		}
		for _, e := range entries {
			f, ok := known[e.FileHash]
			if !ok {
				report.Issues = append(report.Issues, Issue{
					Path:    e.Path,
					Problem: "file metadata missing for " + e.FileHash,
				})
				continue
			}
			if f.Size != e.Size {
				report.Issues = append(report.Issues, Issue{
					Path:    e.Path,
					Problem: "manifest size does not match file metadata",
				})
			}
		}
	}
	return nil
}

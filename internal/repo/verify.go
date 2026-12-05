package repo

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"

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
	Files  int
	Chunks int
	Issues []VerifyIssue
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

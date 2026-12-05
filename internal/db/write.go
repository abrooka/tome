package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type ChunkRecord struct {
	Seq  int
	Hash string
	Size int64
}

type FileRecord struct {
	Hash      string
	Size      int64
	Layout    string // "whole" or "chunked"
	Chunker   string
	ChunkSize int64
	Chunks    []ChunkRecord
}

// CommitWrite is the metadata transaction that makes a commit visible.
type CommitWrite struct {
	Hash         string
	ParentHash   string
	ManifestHash string
	AuthorName   string
	AuthorEmail  string
	Message      string
	CreatedAtNS  int64

	Entries []ManifestEntry
	Files   []FileRecord

	RefName     string
	UpdatedBy   string
	UpdatedAtNS int64
}

// WriteCommit stores file metadata, the manifest, the commit and the ref in one
// transaction, with the ref last.
func WriteCommit(ctx context.Context, d *sql.DB, w CommitWrite) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := writeMetadata(ctx, tx, w); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO refs (name, commit_hash, rev, updated_at_ns, updated_by)
		VALUES (?, ?, 1, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			commit_hash = excluded.commit_hash,
			rev = refs.rev + 1,
			updated_at_ns = excluded.updated_at_ns,
			updated_by = excluded.updated_by`,
		w.RefName, w.Hash, w.UpdatedAtNS, nullableString(w.UpdatedBy)); err != nil {
		return fmt.Errorf("update ref: %w", err)
	}

	return tx.Commit()
}

// WriteCommitMetadata stores file metadata, the manifest and the commit without
// touching any ref. It is used by the server and by fetch.
func WriteCommitMetadata(ctx context.Context, d *sql.DB, w CommitWrite) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := writeMetadata(ctx, tx, w); err != nil {
		return err
	}
	return tx.Commit()
}

func writeMetadata(ctx context.Context, tx *sql.Tx, w CommitWrite) error {
	if err := writeFiles(ctx, tx, w.Files); err != nil {
		return err
	}
	if err := writeManifest(ctx, tx, w.ManifestHash, w.Entries); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO commits
			(hash, parent_hash, manifest_hash, author_name, author_email, message,
			 created_at_ns, received_at_ns)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(hash) DO UPDATE SET received_at_ns = excluded.received_at_ns`,
		w.Hash, nullableString(w.ParentHash), w.ManifestHash,
		w.AuthorName, nullableString(w.AuthorEmail), w.Message, w.CreatedAtNS,
		time.Now().UnixNano()); err != nil {
		return fmt.Errorf("insert commit: %w", err)
	}
	return nil
}

func writeFiles(ctx context.Context, tx *sql.Tx, files []FileRecord) error {
	for _, f := range files {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO files
				(file_hash, size, layout, chunker, chunk_size, chunk_count)
			VALUES (?, ?, ?, ?, ?, ?)`,
			f.Hash, f.Size, f.Layout, nullableString(f.Chunker),
			nullableNS(f.ChunkSize), len(f.Chunks)); err != nil {
			return fmt.Errorf("insert file %s: %w", f.Hash, err)
		}
		for _, c := range f.Chunks {
			if _, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO file_chunks (file_hash, seq, chunk_hash, chunk_size)
				VALUES (?, ?, ?, ?)`,
				f.Hash, c.Seq, c.Hash, c.Size); err != nil {
				return fmt.Errorf("insert chunk %s/%d: %w", f.Hash, c.Seq, err)
			}
		}
	}
	return nil
}

func writeManifest(ctx context.Context, tx *sql.Tx, hash string, entries []ManifestEntry) error {
	res, err := tx.ExecContext(ctx,
		"INSERT OR IGNORE INTO manifests (hash, entry_count) VALUES (?, ?)", hash, len(entries))
	if err != nil {
		return fmt.Errorf("insert manifest: %w", err)
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 0 {
		return nil
	}

	for _, e := range entries {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO manifest_entries
				(manifest_hash, path, path_fold, file_hash, size, mtime_ns, mode)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			hash, e.Path, e.PathFold, e.FileHash, e.Size,
			nullableNS(e.MTimeNS), int64(e.Mode)); err != nil {
			return fmt.Errorf("insert manifest entry %s: %w", e.Path, err)
		}
	}
	return nil
}

package db

import (
	"context"
	"database/sql"
	"errors"
)

func ListRefs(ctx context.Context, d *sql.DB) ([]Ref, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT name, commit_hash, rev, updated_at_ns, COALESCE(updated_by, '')
		FROM refs ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var refs []Ref
	for rows.Next() {
		var ref Ref
		if err := rows.Scan(&ref.Name, &ref.CommitHash, &ref.Rev, &ref.UpdatedAtNS, &ref.UpdatedBy); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

func CreateRef(ctx context.Context, d *sql.DB, name, commitHash string, updatedAtNS int64, updatedBy string) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO refs (name, commit_hash, rev, updated_at_ns, updated_by)
		VALUES (?, ?, 1, ?, ?)`,
		name, commitHash, updatedAtNS, nullableString(updatedBy))
	return err
}

// DeleteRef removes a branch ref, returning ErrNotFound when it does not exist.
func DeleteRef(ctx context.Context, d *sql.DB, name string) error {
	res, err := d.ExecContext(ctx, `DELETE FROM refs WHERE name = ?`, name)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RenameRef renames a branch ref in place, preserving its commit and revision.
// It returns ErrNotFound when the old name does not exist.
func RenameRef(ctx context.Context, d *sql.DB, oldName, newName string) error {
	res, err := d.ExecContext(ctx, `UPDATE refs SET name = ? WHERE name = ?`, newName, oldName)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListFiles returns content metadata for every file row, without chunk rows.
func ListFiles(ctx context.Context, d *sql.DB) ([]FileRecord, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT file_hash, size, layout, chunker, chunk_size
		FROM files ORDER BY file_hash`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var files []FileRecord
	for rows.Next() {
		var record FileRecord
		var chunker sql.NullString
		var chunkSize sql.NullInt64
		if err := rows.Scan(&record.Hash, &record.Size, &record.Layout, &chunker, &chunkSize); err != nil {
			return nil, err
		}
		record.Chunker = chunker.String
		record.ChunkSize = chunkSize.Int64
		files = append(files, record)
	}
	return files, rows.Err()
}

// GetFile returns content metadata and the ordered chunk list for a file hash.
func GetFile(ctx context.Context, d *sql.DB, fileHash string) (FileRecord, error) {
	var record FileRecord
	var chunker sql.NullString
	var chunkSize sql.NullInt64
	err := d.QueryRowContext(ctx, `
		SELECT file_hash, size, layout, chunker, chunk_size
		FROM files WHERE file_hash = ?`, fileHash).
		Scan(&record.Hash, &record.Size, &record.Layout, &chunker, &chunkSize)
	if errors.Is(err, sql.ErrNoRows) {
		return FileRecord{}, ErrNotFound
	}
	if err != nil {
		return FileRecord{}, err
	}
	record.Chunker = chunker.String
	record.ChunkSize = chunkSize.Int64

	chunks, err := ListFileChunks(ctx, d, fileHash)
	if err != nil {
		return FileRecord{}, err
	}
	record.Chunks = chunks
	return record, nil
}

func ListFileChunks(ctx context.Context, d *sql.DB, fileHash string) ([]ChunkRecord, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT seq, chunk_hash, chunk_size
		FROM file_chunks WHERE file_hash = ? ORDER BY seq`, fileHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var chunks []ChunkRecord
	for rows.Next() {
		var c ChunkRecord
		if err := rows.Scan(&c.Seq, &c.Hash, &c.Size); err != nil {
			return nil, err
		}
		chunks = append(chunks, c)
	}
	return chunks, rows.Err()
}

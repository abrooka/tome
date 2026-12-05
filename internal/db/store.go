package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrNotFound reports a missing row.
var ErrNotFound = errors.New("not found")

// ErrConflict reports a ref update whose expected revision does not match.
var ErrConflict = errors.New("ref conflict")

// ErrAmbiguousCommit reports a commit prefix matching more than one commit.
var ErrAmbiguousCommit = errors.New("ambiguous commit prefix")

type Ref struct {
	Name        string
	CommitHash  string
	Rev         int64
	UpdatedAtNS int64
	UpdatedBy   string
}

type CommitRecord struct {
	Hash         string
	ParentHash   string
	ManifestHash string
	AuthorName   string
	AuthorEmail  string
	Message      string
	CreatedAtNS  int64
}

type ManifestEntry struct {
	Path     string
	PathFold string
	FileHash string
	Size     int64
	MTimeNS  int64
	Mode     uint32
}

type WorkIndexEntry struct {
	Path        string
	PathFold    string
	Size        int64
	MTimeNS     int64
	CTimeNS     int64
	FileID      string
	Mode        uint32
	FileHash    string
	IndexedAtNS int64
}

func GetRef(ctx context.Context, d *sql.DB, name string) (Ref, error) {
	var ref Ref
	err := d.QueryRowContext(ctx, `
		SELECT name, commit_hash, rev, updated_at_ns, COALESCE(updated_by, '')
		FROM refs WHERE name = ?`, name).
		Scan(&ref.Name, &ref.CommitHash, &ref.Rev, &ref.UpdatedAtNS, &ref.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return Ref{}, ErrNotFound
	}
	if err != nil {
		return Ref{}, err
	}
	return ref, nil
}

func GetCommit(ctx context.Context, d *sql.DB, hash string) (CommitRecord, error) {
	var c CommitRecord
	err := d.QueryRowContext(ctx, `
		SELECT hash, COALESCE(parent_hash, ''), manifest_hash,
		       author_name, COALESCE(author_email, ''), message, created_at_ns
		FROM commits WHERE hash = ?`, hash).
		Scan(&c.Hash, &c.ParentHash, &c.ManifestHash, &c.AuthorName, &c.AuthorEmail, &c.Message, &c.CreatedAtNS)
	if errors.Is(err, sql.ErrNoRows) {
		return CommitRecord{}, ErrNotFound
	}
	if err != nil {
		return CommitRecord{}, err
	}
	return c, nil
}

// FindCommitByPrefix resolves a lowercase hex commit prefix to a full hash.
func FindCommitByPrefix(ctx context.Context, d *sql.DB, prefix string) (string, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT hash FROM commits WHERE hash LIKE ? ORDER BY hash LIMIT 2`, prefix+"%")
	if err != nil {
		return "", err
	}
	defer rows.Close()

	var hashes []string
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return "", err
		}
		hashes = append(hashes, hash)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	switch len(hashes) {
	case 0:
		return "", ErrNotFound
	case 1:
		return hashes[0], nil
	default:
		return "", ErrAmbiguousCommit
	}
}

func ListManifestEntries(ctx context.Context, d *sql.DB, manifestHash string) ([]ManifestEntry, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT path, path_fold, file_hash, size, COALESCE(mtime_ns, 0), mode
		FROM manifest_entries WHERE manifest_hash = ? ORDER BY path`, manifestHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []ManifestEntry
	for rows.Next() {
		var e ManifestEntry
		if err := rows.Scan(&e.Path, &e.PathFold, &e.FileHash, &e.Size, &e.MTimeNS, &e.Mode); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func LoadWorkIndex(ctx context.Context, d *sql.DB) (map[string]WorkIndexEntry, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT path, path_fold, size, COALESCE(mtime_ns, 0), COALESCE(ctime_ns, 0),
		       COALESCE(file_id, ''), mode, file_hash, indexed_at_ns
		FROM work_index`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	index := make(map[string]WorkIndexEntry)
	for rows.Next() {
		var e WorkIndexEntry
		if err := rows.Scan(&e.Path, &e.PathFold, &e.Size, &e.MTimeNS, &e.CTimeNS,
			&e.FileID, &e.Mode, &e.FileHash, &e.IndexedAtNS); err != nil {
			return nil, err
		}
		index[e.Path] = e
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return index, nil
}

// UpdateWorkIndex applies upserts and removes stale paths in one transaction.
func UpdateWorkIndex(ctx context.Context, d *sql.DB, upserts []WorkIndexEntry, stale []string) error {
	if len(upserts) == 0 && len(stale) == 0 {
		return nil
	}

	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if len(upserts) > 0 {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO work_index
				(path, path_fold, size, mtime_ns, ctime_ns, file_id, mode, file_hash, indexed_at_ns)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(path) DO UPDATE SET
				path_fold = excluded.path_fold,
				size = excluded.size,
				mtime_ns = excluded.mtime_ns,
				ctime_ns = excluded.ctime_ns,
				file_id = excluded.file_id,
				mode = excluded.mode,
				file_hash = excluded.file_hash,
				indexed_at_ns = excluded.indexed_at_ns`)
		if err != nil {
			return err
		}
		defer stmt.Close()

		for _, e := range upserts {
			if _, err := stmt.ExecContext(ctx, e.Path, e.PathFold, e.Size,
				nullableNS(e.MTimeNS), nullableNS(e.CTimeNS), nullableString(e.FileID),
				e.Mode, e.FileHash, e.IndexedAtNS); err != nil {
				return fmt.Errorf("index %s: %w", e.Path, err)
			}
		}
	}

	for _, path := range stale {
		if _, err := tx.ExecContext(ctx, "DELETE FROM work_index WHERE path = ?", path); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func nullableNS(ns int64) any {
	if ns == 0 {
		return nil
	}
	return ns
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

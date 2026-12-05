package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func ListCommitHashes(ctx context.Context, d *sql.DB) ([]string, error) {
	return listHashes(ctx, d, "SELECT hash FROM commits")
}

// ListCommitReceipts returns each commit hash with the time its metadata was
// written to this database.
func ListCommitReceipts(ctx context.Context, d *sql.DB) (map[string]int64, error) {
	rows, err := d.QueryContext(ctx, "SELECT hash, received_at_ns FROM commits")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	receipts := make(map[string]int64)
	for rows.Next() {
		var hash string
		var at int64
		if err := rows.Scan(&hash, &at); err != nil {
			return nil, err
		}
		receipts[hash] = at
	}
	return receipts, rows.Err()
}

func ListManifestHashes(ctx context.Context, d *sql.DB) ([]string, error) {
	return listHashes(ctx, d, "SELECT hash FROM manifests")
}

func ListFileHashes(ctx context.Context, d *sql.DB) ([]string, error) {
	return listHashes(ctx, d, "SELECT file_hash FROM files")
}

func listHashes(ctx context.Context, d *sql.DB, query string) ([]string, error) {
	rows, err := d.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hashes []string
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return nil, err
		}
		hashes = append(hashes, hash)
	}
	return hashes, rows.Err()
}

// PruneSet lists metadata rows that are unreachable from any ref.
type PruneSet struct {
	Commits   []string
	Manifests []string
	Files     []string
}

func (p PruneSet) empty() bool {
	return len(p.Commits) == 0 && len(p.Manifests) == 0 && len(p.Files) == 0
}

// PruneMetadata deletes unreachable rows in one transaction. Callers must make
// sure no reachable manifest still references a pruned file.
func PruneMetadata(ctx context.Context, d *sql.DB, set PruneSet) error {
	if set.empty() {
		return nil
	}

	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := deleteIn(ctx, tx, "manifest_entries", "manifest_hash", set.Manifests); err != nil {
		return err
	}
	if err := deleteIn(ctx, tx, "manifests", "hash", set.Manifests); err != nil {
		return err
	}
	if err := deleteIn(ctx, tx, "commits", "hash", set.Commits); err != nil {
		return err
	}
	if err := deleteIn(ctx, tx, "file_chunks", "file_hash", set.Files); err != nil {
		return err
	}
	if err := deleteIn(ctx, tx, "files", "file_hash", set.Files); err != nil {
		return err
	}
	return tx.Commit()
}

func deleteIn(ctx context.Context, tx *sql.Tx, table, column string, values []string) error {
	const batch = 500
	for start := 0; start < len(values); start += batch {
		end := start + batch
		if end > len(values) {
			end = len(values)
		}
		args := make([]any, 0, end-start)
		placeholders := make([]string, 0, end-start)
		for _, v := range values[start:end] {
			args = append(args, v)
			placeholders = append(placeholders, "?")
		}
		query := fmt.Sprintf("DELETE FROM %s WHERE %s IN (%s)",
			table, column, strings.Join(placeholders, ","))
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	return nil
}

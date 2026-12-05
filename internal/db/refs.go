package db

import (
	"context"
	"database/sql"
	"errors"
)

// UpdateRefCAS moves a ref only when its current revision matches expectedRev.
// A ref that does not exist counts as revision 0, so the first push passes
// expectedRev 0. Returns ErrConflict when the expectation is stale.
func UpdateRefCAS(ctx context.Context, d *sql.DB, name, commitHash string, expectedRev int64, updatedAtNS int64, updatedBy string) (Ref, error) {
	if expectedRev == 0 {
		if _, err := d.ExecContext(ctx, `
			INSERT INTO refs (name, commit_hash, rev, updated_at_ns, updated_by)
			VALUES (?, ?, 1, ?, ?)
			ON CONFLICT(name) DO NOTHING`,
			name, commitHash, updatedAtNS, nullableString(updatedBy)); err != nil {
			return Ref{}, err
		}
		ref, err := GetRef(ctx, d, name)
		if err != nil {
			return Ref{}, err
		}
		if ref.CommitHash != commitHash {
			return Ref{}, ErrConflict
		}
		return ref, nil
	}

	res, err := d.ExecContext(ctx, `
		UPDATE refs SET commit_hash = ?, rev = rev + 1, updated_at_ns = ?, updated_by = ?
		WHERE name = ? AND rev = ?`,
		commitHash, updatedAtNS, nullableString(updatedBy), name, expectedRev)
	if err != nil {
		return Ref{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Ref{}, err
	}
	if n == 0 {
		return Ref{}, ErrConflict
	}
	return GetRef(ctx, d, name)
}

// SetRef points a ref at an existing commit, creating it at revision 1 or
// incrementing an existing revision. Callers are responsible for validating
// that the move is a fast-forward.
func SetRef(ctx context.Context, d *sql.DB, name, commitHash string, updatedAtNS int64, updatedBy string) (Ref, error) {
	if _, err := d.ExecContext(ctx, `
		INSERT INTO refs (name, commit_hash, rev, updated_at_ns, updated_by)
		VALUES (?, ?, 1, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			commit_hash = excluded.commit_hash,
			rev = refs.rev + 1,
			updated_at_ns = excluded.updated_at_ns,
			updated_by = excluded.updated_by`,
		name, commitHash, updatedAtNS, nullableString(updatedBy)); err != nil {
		return Ref{}, err
	}
	return GetRef(ctx, d, name)
}

// UpstreamRef records the last remotely observed state of a branch.
type UpstreamRef struct {
	Name        string
	CommitHash  string
	Rev         int64
	FetchedAtNS int64
}

func GetUpstreamRef(ctx context.Context, d *sql.DB, name string) (UpstreamRef, error) {
	var ref UpstreamRef
	err := d.QueryRowContext(ctx, `
		SELECT name, commit_hash, rev, fetched_at_ns
		FROM upstream_refs WHERE name = ?`, name).
		Scan(&ref.Name, &ref.CommitHash, &ref.Rev, &ref.FetchedAtNS)
	if errors.Is(err, sql.ErrNoRows) {
		return UpstreamRef{}, ErrNotFound
	}
	if err != nil {
		return UpstreamRef{}, err
	}
	return ref, nil
}

func SetUpstreamRef(ctx context.Context, d *sql.DB, name, commitHash string, rev, fetchedAtNS int64) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO upstream_refs (name, commit_hash, rev, fetched_at_ns)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			commit_hash = excluded.commit_hash,
			rev = excluded.rev,
			fetched_at_ns = excluded.fetched_at_ns`,
		name, commitHash, rev, fetchedAtNS)
	return err
}

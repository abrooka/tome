package db

import (
	"context"
	"database/sql"
	"errors"
)

type CheckoutRecord struct {
	ID           string
	TargetCommit string
	State        string
	StartedAtNS  int64
	FinishedAtNS int64
}

type CheckoutOp struct {
	ID          string
	CheckoutID  string
	Seq         int64
	Path        string
	Action      string // "write" or "delete"
	FileHash    string
	TempPath    string
	State       string // "pending", "done" or "failed"
	Error       string
	UpdatedAtNS int64
}

// LatestOpenCheckout returns the most recent checkout that has not finished.
// A running checkout means the process stopped mid-way; a failed one means an
// operation returned an error. Both can be resumed.
func LatestOpenCheckout(ctx context.Context, d *sql.DB) (CheckoutRecord, error) {
	var rec CheckoutRecord
	var finished sql.NullInt64
	err := d.QueryRowContext(ctx, `
		SELECT id, target_commit, state, started_at_ns, finished_at_ns
		FROM checkouts
		WHERE state IN ('running', 'failed')
		ORDER BY started_at_ns DESC LIMIT 1`).
		Scan(&rec.ID, &rec.TargetCommit, &rec.State, &rec.StartedAtNS, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return CheckoutRecord{}, ErrNotFound
	}
	if err != nil {
		return CheckoutRecord{}, err
	}
	rec.FinishedAtNS = finished.Int64
	return rec, nil
}

// StartCheckout records a running checkout and its planned operations in one
// transaction, so a crash can never leave ops without their journal row.
func StartCheckout(ctx context.Context, d *sql.DB, rec CheckoutRecord, ops []CheckoutOp) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO checkouts (id, target_commit, state, started_at_ns)
		VALUES (?, ?, ?, ?)`,
		rec.ID, rec.TargetCommit, rec.State, rec.StartedAtNS); err != nil {
		return err
	}

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO checkout_ops
			(id, checkout_id, seq, path, action, file_hash, temp_path, state, error, updated_at_ns)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, op := range ops {
		if _, err := stmt.ExecContext(ctx, op.ID, op.CheckoutID, op.Seq, op.Path,
			op.Action, nullableString(op.FileHash), nullableString(op.TempPath),
			op.State, op.UpdatedAtNS); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func ListCheckoutOps(ctx context.Context, d *sql.DB, checkoutID string) ([]CheckoutOp, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, checkout_id, seq, path, action,
		       COALESCE(file_hash, ''), COALESCE(temp_path, ''),
		       state, COALESCE(error, ''), updated_at_ns
		FROM checkout_ops WHERE checkout_id = ? ORDER BY seq`, checkoutID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ops []CheckoutOp
	for rows.Next() {
		var op CheckoutOp
		if err := rows.Scan(&op.ID, &op.CheckoutID, &op.Seq, &op.Path, &op.Action,
			&op.FileHash, &op.TempPath, &op.State, &op.Error, &op.UpdatedAtNS); err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

func SetCheckoutOpState(ctx context.Context, d *sql.DB, id, state, errText string, updatedAtNS int64) error {
	_, err := d.ExecContext(ctx, `
		UPDATE checkout_ops SET state = ?, error = ?, updated_at_ns = ?
		WHERE id = ?`,
		state, nullableString(errText), updatedAtNS, id)
	return err
}

func FinishCheckout(ctx context.Context, d *sql.DB, id, state string, finishedAtNS int64) error {
	res, err := d.ExecContext(ctx, `
		UPDATE checkouts SET state = ?, finished_at_ns = ? WHERE id = ?`,
		state, finishedAtNS, id)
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

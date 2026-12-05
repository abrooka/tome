package db

import (
	"context"
	"database/sql"
	"errors"
)

// CheckoutState records the commit the work tree last matched.
type CheckoutState struct {
	CommitHash  string
	UpdatedAtNS int64
}

func GetCheckoutState(ctx context.Context, d *sql.DB) (CheckoutState, error) {
	var state CheckoutState
	err := d.QueryRowContext(ctx, `
		SELECT commit_hash, updated_at_ns FROM checkout_state WHERE id = 1`).
		Scan(&state.CommitHash, &state.UpdatedAtNS)
	if errors.Is(err, sql.ErrNoRows) {
		return CheckoutState{}, ErrNotFound
	}
	if err != nil {
		return CheckoutState{}, err
	}
	return state, nil
}

func SetCheckoutState(ctx context.Context, d *sql.DB, commitHash string, updatedAtNS int64) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO checkout_state (id, commit_hash, updated_at_ns)
		VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			commit_hash = excluded.commit_hash,
			updated_at_ns = excluded.updated_at_ns`,
		commitHash, updatedAtNS)
	return err
}

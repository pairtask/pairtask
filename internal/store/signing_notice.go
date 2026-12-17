package store

import (
	"context"
	"database/sql"
	"errors"
)

// A paired workspace on a version that can't sign (#395) was once told how
// to update by a notice from pairtask. Since nothing goes out unsigned
// (#662), nothing reaches such a version: only its signing state is
// recorded, once per state, and this side's operator sees the alert. A
// newer chat still draws such a notice from an older sender as a card.

// noteSigning records the contact's signing state when it differs from the
// one last recorded. It runs in the transaction that recorded the version,
// so a failure keeps the version unrecorded for a retry.
func noteSigning(ctx context.Context, tx *sql.Tx, contact, state string) error {
	told, found, err := toldSigning(ctx, tx, contact)
	if err != nil {
		return err
	}
	if !changedSigning(found, told, state) {
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE peer_contacts SET signing_notice = ? WHERE identity_key = ?`, state, contact)
	return err
}

// toldSigning is the signing state last recorded for the contact; found is
// false when the contact is gone.
func toldSigning(ctx context.Context, tx *sql.Tx, contact string) (string, bool, error) {
	var told string
	err := tx.QueryRowContext(ctx, `SELECT signing_notice FROM peer_contacts WHERE identity_key = ?`, contact).Scan(&told)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return told, err == nil, err
}

// changedSigning: the contact is there and its state isn't the one last
// recorded.
func changedSigning(found bool, told, state string) bool {
	return found && told != state
}

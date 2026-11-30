package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Allowing a blocked workspace (#507): the operator lifts the block, so a
// space that grants the workspace may connect it again. Nothing is paired
// by it, and a pause stays a pause.

// ContactAllow lifts the block of a contact under the operator's
// operation ID and audit row.
type ContactAllow struct {
	OperationID, Contact string
	AuditID              int64
	At                   time.Time
}

const contactAllowSchema = `
CREATE TABLE IF NOT EXISTS contact_allow_results (
    operation_id TEXT PRIMARY KEY,
    lifted       INTEGER NOT NULL
);
`

// AllowContact lifts the contact's block in one transaction with its
// audit; lifted is false when it wasn't blocked. A retry answers the
// first result and lifts nothing blocked since.
func (s *Store) AllowContact(ctx context.Context, r ContactAllow) (lifted bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if lifted, err = allowIn(ctx, tx, r); err != nil {
		return false, err
	}
	return lifted, tx.Commit()
}

func allowIn(ctx context.Context, tx *sql.Tx, r ContactAllow) (bool, error) {
	op := operation{r.OperationID, "allow", r.Contact, operationFingerprint("allow", r.Contact), r.AuditID, r.At}
	if err := requireKnown(ctx, tx, contactKey(r.Contact)); err != nil {
		return false, err
	}
	replay, err := registered(ctx, tx, op)
	if err != nil {
		return false, err
	}
	lifted, detail, err := allowOutcome(ctx, tx, r, replay)
	if err != nil {
		return false, err
	}
	if err := register(ctx, tx, op, replay); err != nil {
		return false, err
	}
	return lifted, finishPauseAudit(ctx, tx, pauseAudit{r.AuditID, detail, replay})
}

// allowOutcome is a retry's first result, or the block lifted now, with
// what the audit records.
func allowOutcome(ctx context.Context, tx *sql.Tx, r ContactAllow, replay bool) (bool, string, error) {
	if replay {
		var lifted bool
		err := tx.QueryRowContext(ctx, `SELECT lifted FROM contact_allow_results WHERE operation_id = ?`, r.OperationID).Scan(&lifted)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		return lifted, "allow (replayed)", err
	}
	lifted, err := unblockSpace(ctx, tx, r.Contact)
	if err != nil {
		return false, "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO contact_allow_results (operation_id, lifted) VALUES (?, ?)`, r.OperationID, lifted)
	detail := "not blocked"
	if lifted {
		detail = "allowed"
	}
	return lifted, detail, err
}

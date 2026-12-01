package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// A contact whose messages this side refuses because its inbox here is
// full is on hold from the first such refusal until the inbox has room
// again (#511): an accepted message, or a read or acknowledgment that
// brings it under its bound, ends the hold. The next refusal starts a new
// one, with its own start, so each hold is told once.

const inboundHoldsSchema = `
CREATE TABLE IF NOT EXISTS inbound_holds (
 contact TEXT PRIMARY KEY,
 since TEXT NOT NULL,
 refused INTEGER NOT NULL
);`

// InboundHold is a hold on the contact's messages here: since its first
// refusal, and how many refusals it made.
type InboundHold struct {
	Since   time.Time
	Refused int
}

// noteInboxRefusal records one refusal by the unread bound: the start of a
// hold, or one more in the hold already on.
func noteInboxRefusal(ctx context.Context, tx *sql.Tx, contact string, at time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO inbound_holds (contact, since, refused) VALUES (?, ?, 1)
ON CONFLICT(contact) DO UPDATE SET refused = refused + 1`, contact, msgStamp(at))
	return err
}

// unreadRefusal: the contact's unread bound, the one that marking read and
// acknowledging free, is what turns m away. A message to agents meets
// their import backlog instead, and a review request its own limits:
// reading frees neither, so neither starts a hold.
func unreadRefusal(ctx context.Context, tx *sql.Tx, contact string, m messaging.Message) (bool, error) {
	if len(m.To) > 0 {
		return false, nil
	}
	waiting, bytes, err := inboxWaiting(ctx, tx, contact)
	return err == nil && !unreadBudget.holds(budget{waiting, bytes + len(m.Text)}), err
}

// InboundHold reads the hold on the contact's messages; ok is false when
// none is on.
func (p *PeerMessages) InboundHold(ctx context.Context, contact string) (InboundHold, bool, error) {
	var h InboundHold
	var since string
	err := p.db.QueryRowContext(ctx, `SELECT since, refused FROM inbound_holds WHERE contact = ?`, contact).Scan(&since, &h.Refused)
	if errors.Is(err, sql.ErrNoRows) {
		return h, false, nil
	}
	if err != nil {
		return h, false, err
	}
	h.Since, err = time.Parse(time.RFC3339Nano, since)
	return h, err == nil, err
}

// endHoldIfRoom ends the contact's hold once its inbox is under its bound.
func endHoldIfRoom(ctx context.Context, tx *sql.Tx, contact string) error {
	waiting, _, err := inboxWaiting(ctx, tx, contact)
	if err != nil || waiting >= messaging.UnreadMessages {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM inbound_holds WHERE contact = ?`, contact)
	return err
}

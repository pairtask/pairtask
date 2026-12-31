package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// WaitingFor is contact's entry of WaitingNow, found is false when none of
// its messages waits; one contact's rows only, by its index.
func (p *PeerMessages) WaitingFor(ctx context.Context, contact string) (OutboxHold, bool, error) {
	var h OutboxHold
	var since sql.NullString
	err := p.db.QueryRowContext(ctx, `SELECT COUNT(*), MIN(created_at) FROM peer_messages
WHERE contact = ?1 AND direction = 'out' AND state = ?2
  AND pairing_epoch = COALESCE((SELECT pairing_epoch FROM peer_contacts WHERE identity_key = ?1), 1)`, contact, messaging.StateQueued).Scan(&h.Queued, &since)
	if err != nil || h.Queued == 0 {
		return OutboxHold{}, false, err
	}
	h.Since, err = time.Parse(time.RFC3339Nano, since.String)
	return h, err == nil, err
}

// WaitingKinds counts contact's queued messages, and those of them that
// belong to no room.
func (p *PeerMessages) WaitingKinds(ctx context.Context, contact string) (all, direct int, err error) {
	err = p.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) - COUNT(r.message_id) FROM peer_messages m
LEFT JOIN peer_message_rooms r ON r.contact = m.contact AND r.direction = m.direction AND r.message_id = m.message_id
  AND r.pairing_epoch = COALESCE(NULLIF(m.pairing_epoch, 0), 1)
WHERE m.contact = ?1 AND m.direction = 'out' AND m.state = ?2 AND m.pairing_epoch = `+currentEpochOf1, contact, messaging.StateQueued).Scan(&all, &direct)
	return all, direct, err
}

// WaitingNow is, by contact, this side's messages in the current pairing
// not delivered yet, whatever keeps them: how many, and since the oldest
// was sent (#437).
func (p *PeerMessages) WaitingNow(ctx context.Context) (map[string]OutboxHold, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT m.contact, COUNT(*), MIN(m.created_at) FROM peer_messages m
WHERE m.direction = 'out' AND m.state = ?1
  AND m.pairing_epoch = COALESCE((SELECT ce.pairing_epoch FROM peer_contacts ce WHERE ce.identity_key = m.contact), 1)
GROUP BY m.contact`, messaging.StateQueued)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]OutboxHold{}
	for rows.Next() {
		var contact, since string
		var h OutboxHold
		if err := rows.Scan(&contact, &h.Queued, &since); err != nil {
			return nil, err
		}
		if h.Since, err = time.Parse(time.RFC3339Nano, since); err != nil {
			return nil, err
		}
		out[contact] = h
	}
	return out, rows.Err()
}

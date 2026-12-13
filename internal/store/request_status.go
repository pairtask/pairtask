package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

const requestStatusIndexes = `
CREATE INDEX IF NOT EXISTS peer_messages_local_send ON peer_messages(local_id, from_agent) WHERE direction='out';
CREATE INDEX IF NOT EXISTS metadata_replies ON message_metadata(in_reply_to, seq) WHERE in_reply_to != '';
`

// PairedRequestStatus follows the local message ID across the outbox and the
// broker's validated reply binding. Only the original sender can read it.
func (s *Store) PairedRequestStatus(ctx context.Context, agent, id string) (*protocol.PairedRequestStatus, error) {
	var v protocol.PairedRequestStatus
	var queued, delivered string
	err := s.db.QueryRowContext(ctx, `
SELECT pm.local_id, pm.contact, pm.state, pm.created_at, COALESCE(pm.delivered_at,''), pm.reason,
  CASE WHEN pc.pairing_epoch != pm.pairing_epoch OR pc.unpaired_at != '' OR pc.peer_state='unpaired' THEN 'ended'
       WHEN pc.paused_at != '' OR pc.space_held_since != '' THEN 'paused' ELSE '' END,
  COALESCE((SELECT reply.message_id FROM message_metadata reply
    WHERE reply.in_reply_to != '' AND reply.in_reply_to=pm.local_id AND reply.origin='remote'
      AND reply.remote_contact=pm.contact AND COALESCE(reply.remote_epoch,1)=pm.pairing_epoch
      AND reply.remote_reply_author=2
    ORDER BY reply.seq LIMIT 1),'')
FROM peer_messages pm JOIN peer_contacts pc ON pc.identity_key=pm.contact
WHERE pm.local_id=? AND pm.from_agent=? AND pm.direction='out'
ORDER BY pm.created_at DESC, pm.rowid DESC LIMIT 1`, id, agent).
		Scan(&v.MessageID, &v.Workspace, &v.Delivery, &queued, &delivered, &v.Refusal, &v.Link, &v.ReplyID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v.QueuedAt, err = time.Parse(time.RFC3339Nano, queued)
	if err != nil {
		return nil, err
	}
	v.DeliveredAt, err = optionalMessageTime(delivered)
	return &v, err
}

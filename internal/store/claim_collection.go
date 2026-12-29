package store

import (
	"context"
	"database/sql"
	"time"
)

// pruneClaims forgets claims and notices when their retained subject goes.
// Pending durable imports keep their subject and claims until acknowledged.
func pruneClaims(ctx context.Context, tx *sql.Tx, contact string, now time.Time) error {
	for _, query := range []string{
		`DELETE FROM remote_claims WHERE contact=?1 AND NOT EXISTS
(SELECT 1 FROM peer_messages pm WHERE pm.contact=remote_claims.contact AND pm.pairing_epoch=remote_claims.pairing_epoch
AND pm.direction='out' AND pm.message_id=remote_claims.message_id)`,
		`DELETE FROM claim_notices_out WHERE contact=?1 AND NOT EXISTS
(SELECT 1 FROM remote_imports ri WHERE ri.contact=claim_notices_out.contact AND ri.pairing_epoch=claim_notices_out.pairing_epoch
AND ri.remote_id=claim_notices_out.remote_id)`,
		`DELETE FROM room_claim_states WHERE contact=?1 AND message_id!='' AND NOT EXISTS
(SELECT 1 FROM message_metadata mm WHERE mm.message_id=room_claim_states.message_id)`,
	} {
		if _, err := tx.ExecContext(ctx, query, contact); err != nil {
			return err
		}
	}
	return pruneToldClaims(ctx, tx, contact, now)
}

// pruneToldClaims forgets what hosts told of messages that are gone here.
// One told a day or less ago may be ahead of its message, and stays.
func pruneToldClaims(ctx context.Context, tx *sql.Tx, contact string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM room_claims_told WHERE contact=?1 AND received_at < ?2 AND NOT EXISTS
(SELECT 1 FROM peer_messages pm WHERE pm.contact=?1 AND pm.pairing_epoch=room_claims_told.pairing_epoch AND pm.message_id=room_claims_told.message_id)
AND NOT EXISTS (SELECT 1 FROM remote_imports ri WHERE ri.contact=?1 AND ri.pairing_epoch=room_claims_told.pairing_epoch AND ri.remote_id=room_claims_told.message_id)`,
		contact, stamp(now.Add(-24*time.Hour)))
	return err
}

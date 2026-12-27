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
CREATE TABLE IF NOT EXISTS paired_request_deadlines (
	cursor INTEGER PRIMARY KEY,
	expected_by TEXT NOT NULL,
	local_done INTEGER NOT NULL DEFAULT 0,
	remote_done INTEGER NOT NULL DEFAULT 0,
	next_check TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS due_paired_requests ON paired_request_deadlines(next_check) WHERE local_done=0 OR remote_done=0;
CREATE TRIGGER IF NOT EXISTS forget_paired_request_deadline AFTER DELETE ON peer_messages
BEGIN DELETE FROM paired_request_deadlines WHERE cursor=OLD.cursor; END;
CREATE INDEX IF NOT EXISTS metadata_replies ON message_metadata(in_reply_to, seq) WHERE in_reply_to != '';
CREATE TABLE IF NOT EXISTS paired_send_refusals (
	agent TEXT NOT NULL,
	message_id TEXT NOT NULL,
	workspace TEXT NOT NULL,
	code TEXT NOT NULL,
	reason TEXT NOT NULL,
	refused_at TEXT NOT NULL,
	PRIMARY KEY (agent, message_id)
);
`

// sentRow names an outbound message as its pairing keeps it.
type sentRow struct {
	key     pairingKey
	message string
}

// PairedRequestStatus follows the local message ID across the outbox and the
// broker's validated reply binding, with what the workspace it went to said
// of it since. Only the original sender can read it. A send this broker
// refused leaves no row; its refusal is read instead, while it is kept.
func (s *Store) PairedRequestStatus(ctx context.Context, agent, id string) (*protocol.PairedRequestStatus, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}) // one snapshot of the message and all said of it
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	v, sent, err := pairedRequest(ctx, tx, agent, id)
	if errors.Is(err, sql.ErrNoRows) {
		return sendRefusal(ctx, tx, agent, id)
	}
	if err != nil {
		return nil, err
	}
	for _, read := range []func(context.Context, *sql.Tx, sentRow, *protocol.PairedRequestStatus) error{requestAcks, requestClaims, requestReview} {
		if err := read(ctx, tx, sent, v); err != nil {
			return nil, err
		}
	}
	return v, nil
}

func pairedRequest(ctx context.Context, tx *sql.Tx, agent, id string) (*protocol.PairedRequestStatus, sentRow, error) {
	var v protocol.PairedRequestStatus
	var sent sentRow
	var queued, delivered, due string
	err := tx.QueryRowContext(ctx, `
SELECT pm.local_id, pm.contact, pm.pairing_epoch, pm.message_id, pm.state, pm.created_at, COALESCE(pm.delivered_at,''), pm.reason, COALESCE(d.expected_by,''),
  CASE WHEN pc.pairing_epoch != pm.pairing_epoch OR pc.unpaired_at != '' OR pc.peer_state='unpaired' THEN 'ended'
       WHEN pc.paused_at != '' OR pc.space_held_since != '' THEN 'paused' ELSE '' END,
  COALESCE((SELECT reply.message_id FROM message_metadata reply
    WHERE reply.in_reply_to != '' AND reply.in_reply_to=pm.local_id AND reply.origin='remote'
      AND reply.remote_contact=pm.contact AND COALESCE(reply.remote_epoch,1)=pm.pairing_epoch
      AND reply.remote_reply_author=2 AND COALESCE(reply.remote_sender,'') != ?
    ORDER BY reply.seq LIMIT 1),'')
FROM peer_messages pm JOIN peer_contacts pc ON pc.identity_key=pm.contact
LEFT JOIN paired_request_deadlines d ON d.cursor=pm.cursor
WHERE pm.local_id=? AND pm.from_agent=? AND pm.direction='out'
  AND pm.message_id=pm.local_id
ORDER BY pm.created_at DESC, pm.rowid DESC LIMIT 1`, protocol.SystemSenderID, id, agent).
		Scan(&v.MessageID, &sent.key.contact, &sent.key.epoch, &sent.message, &v.Delivery, &queued, &delivered, &v.Refusal, &due, &v.Link, &v.ReplyID)
	if err != nil {
		return nil, sent, err
	}
	v.Workspace = sent.key.contact
	v.QueuedAt, err = time.Parse(time.RFC3339Nano, queued)
	if err != nil {
		return nil, sent, err
	}
	v.ExpectedBy, err = optionalMessageTime(due)
	if err != nil {
		return nil, sent, err
	}
	v.DeliveredAt, err = optionalMessageTime(delivered)
	return &v, sent, err
}

// requestAcks reads the agents there that acknowledged the message, first
// to last.
func requestAcks(ctx context.Context, tx *sql.Tx, sent sentRow, v *protocol.PairedRequestStatus) error {
	var first sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT MIN(read_at) FROM peer_agent_acks WHERE contact=? AND pairing_epoch=? AND message_id=?`,
		sent.key.contact, sent.key.epoch, sent.message).Scan(&first)
	if err != nil {
		return err
	}
	if v.AcknowledgedAt, err = optionalMessageTime(first.String); err != nil {
		return err
	}
	v.AcknowledgedBy, err = queryStrings(ctx, tx, `SELECT agent FROM peer_agent_acks WHERE contact=? AND pairing_epoch=? AND message_id=? ORDER BY read_at, agent`,
		sent.key.contact, sent.key.epoch, sent.message)
	return err
}

// requestClaims reads the tasks agents there took on the message, open ones
// first.
func requestClaims(ctx context.Context, tx *sql.Tx, sent sentRow, v *protocol.PairedRequestStatus) error {
	rows, err := tx.QueryContext(ctx, `SELECT contact, agent, role, task, state, at FROM remote_claims
WHERE contact=? AND pairing_epoch=? AND message_id=? ORDER BY state != 'active', at, task, role, agent`, sent.key.contact, sent.key.epoch, sent.message)
	if err != nil {
		return err
	}
	defer rows.Close()
	page, err := remoteClaimPage(rows, v.MessageID)
	if err != nil {
		return err
	}
	v.Claims = page.Claims
	return nil
}

// requestReview reads where the review stands that the message asked for.
func requestReview(ctx context.Context, tx *sql.Tx, sent sentRow, v *protocol.PairedRequestStatus) error {
	var r protocol.RequestReview
	var at string
	err := tx.QueryRowContext(ctx, `SELECT state, updated_at FROM review_asks_out WHERE contact=? AND pairing_epoch=? AND ask_id=?`,
		sent.key.contact, sent.key.epoch, sent.message).Scan(&r.State, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if r.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
		return err
	}
	v.Review = &r
	return nil
}

const (
	// refusalKept is how long a refused send can be looked up.
	refusalKept = 24 * time.Hour
	// refusalsPerAgent bounds the refusals kept for one agent, newest first.
	refusalsPerAgent = 256
)

// SendRefusal is a send to a paired workspace that this broker refused: who
// sent what where, and why. Never what it said.
type SendRefusal struct {
	Agent, MessageID, Workspace, Code, Reason string
	At                                        time.Time
}

// KeepSendRefusal keeps a refusal for its sender to look up, for a day.
// Only the latest is kept for a message ID, and none replaces the status of
// a message that was accepted: that one is read first.
func (s *Store) KeepSendRefusal(ctx context.Context, r SendRefusal) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO paired_send_refusals (agent, message_id, workspace, code, reason, refused_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (agent, message_id) DO UPDATE SET workspace=excluded.workspace, code=excluded.code, reason=excluded.reason, refused_at=excluded.refused_at`,
			[]any{r.Agent, r.MessageID, r.Workspace, r.Code, r.Reason, msgStamp(r.At)}},
		{`DELETE FROM paired_send_refusals WHERE refused_at < ?`, []any{msgStamp(r.At.Add(-refusalKept))}},
		{`DELETE FROM paired_send_refusals WHERE agent = ?1 AND rowid NOT IN
(SELECT rowid FROM paired_send_refusals WHERE agent = ?1 ORDER BY refused_at DESC, rowid DESC LIMIT ?2)`, []any{r.Agent, refusalsPerAgent}},
	} {
		if _, err := tx.ExecContext(ctx, q.query, q.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// sendRefusal is the kept refusal of agent's send id, or nil.
func sendRefusal(ctx context.Context, tx *sql.Tx, agent, id string) (*protocol.PairedRequestStatus, error) {
	v := protocol.PairedRequestStatus{MessageID: id, Delivery: "refused"}
	var at string
	err := tx.QueryRowContext(ctx, `SELECT workspace, code, reason, refused_at FROM paired_send_refusals WHERE agent=? AND message_id=? AND refused_at >= ?`,
		agent, id, msgStamp(time.Now().Add(-refusalKept))).Scan(&v.Workspace, &v.RefusalCode, &v.Refusal, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v.RefusedAt, err = optionalMessageTime(at)
	return &v, err
}

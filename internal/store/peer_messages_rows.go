package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

const messageColumns = `cursor, pairing_epoch, contact, direction, message_id, n, created_at, COALESCE(text, ''), text_hash, hash,
    state, class, reason, COALESCE(delivered_at, ''), COALESCE(read_at, ''), receipt,
    COALESCE(from_agent, ''), to_agents, COALESCE(reply_id, ''), COALESCE(reply_author, 0), review_ask,
    ` + ackStateColumn + `, COALESCE(acked_at, ''), to_operator, stored_at`

// storedRow is a row with what only the store compares.
type storedRow struct {
	messaging.Row
	textHash, hash []byte
}

type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// messageKey names one message: a contact, a direction and an ID.
type messageKey struct{ contact, direction, id string }

// messageRow is the message k names in its contact's current pairing (#276).
func messageRow(ctx context.Context, q rowQuerier, k messageKey) (storedRow, bool, error) {
	row := q.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM peer_messages
WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND direction = ?2 AND message_id = ?3`, k.contact, k.direction, k.id)
	r, err := scanMessage(row)
	if errors.Is(err, sql.ErrNoRows) {
		return storedRow{}, false, nil
	}
	return r, err == nil, err
}

func queryRows(ctx context.Context, q rowsQuerier, where string, args ...any) ([]storedRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+messageColumns+` FROM peer_messages `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storedRow
	for rows.Next() {
		r, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func scanMessage(row rowScanner) (storedRow, error) {
	var r storedRow
	var n int64
	var created, delivered, read, acked, stored string
	var to, ask sql.NullString
	err := row.Scan(&r.Cursor, &r.PairingEpoch, &r.Contact, &r.Direction, &r.ID, &n, &created, &r.Text, &r.textHash, &r.hash,
		&r.State, &r.Refusal.Class, &r.Refusal.Reason, &delivered, &read, &r.Receipt,
		&r.From, &to, &r.ReplyTo.ID, &r.ReplyTo.Author, &ask, &r.AckState, &acked, &r.Operator, &stored)
	if err != nil {
		return storedRow{}, err
	}
	if r.Review, err = scanReviewAsk(ask); err != nil {
		return storedRow{}, err
	}
	if r.To, err = groupList(to); err != nil {
		return storedRow{}, err
	}
	r.N = uint64(n)
	if r.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return storedRow{}, err
	}
	if r.DeliveredAt, err = optionalMessageTime(delivered); err != nil {
		return storedRow{}, err
	}
	if r.ReadAt, err = optionalMessageTime(read); err != nil {
		return storedRow{}, err
	}
	if r.AckedAt, err = optionalMessageTime(acked); err != nil {
		return storedRow{}, err
	}
	r.StoredAt, err = time.Parse(time.RFC3339Nano, stored)
	return r, err
}

func optionalMessageTime(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// msgStamp is a fixed-width UTC time, so stored times compare as text in
// time order: RFC3339Nano drops trailing zeros and would not.
func msgStamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000000Z07:00") }

// AgentAcks is the contact's agents that acknowledged this side's message
// id in its current pairing (#276).
func (p *PeerMessages) AgentAcks(ctx context.Context, contact, id string) ([]string, error) {
	return queryStrings(ctx, p.db, `SELECT agent FROM peer_agent_acks
WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND message_id = ?2 ORDER BY agent`, contact, id)
}

// AgentAcksIn is AgentAcks in one of the contact's pairings, the current
// one or an earlier: history, read here alone (#276). Any other epoch is
// messaging.ErrInvalid.
func (p *PeerMessages) AgentAcksIn(ctx context.Context, contact string, epoch int64, id string) ([]string, error) {
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}) // the epoch and the acks from one snapshot
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	k := pairingKey{contact, epoch}
	if _, err := heldPairing(ctx, tx, k); err != nil {
		return nil, err
	}
	return queryStrings(ctx, tx, `SELECT agent FROM peer_agent_acks
WHERE contact = ? AND pairing_epoch = ? AND message_id = ? ORDER BY agent`, k.contact, k.epoch, id)
}

// LocalReads is, for a message received from contact in the pairing epoch
// and imported here, the agents here it was delivered to and those that
// acknowledged it (#488). The operator is not an agent and is left out. A
// message not imported, or imported for no agent, has neither. It only
// reads.
func (p *PeerMessages) LocalReads(ctx context.Context, contact string, epoch int64, id string) (agents, acks []string, err error) {
	rows, err := p.db.QueryContext(ctx, `SELECT i.agent_id, i.acknowledged_at IS NOT NULL FROM remote_imports ri
JOIN durable_inbox i ON i.message_id = ri.local_id
WHERE ri.contact = ? AND ri.pairing_epoch = ? AND ri.remote_id = ? AND ri.state = 'imported' AND i.agent_id != ?
ORDER BY i.agent_id`, contact, epoch, id, protocol.OperatorID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var agent string
		var acked bool
		if err := rows.Scan(&agent, &acked); err != nil {
			return nil, nil, err
		}
		agents = append(agents, agent)
		if acked {
			acks = append(acks, agent)
		}
	}
	return agents, acks, rows.Err()
}

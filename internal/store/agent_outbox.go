package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// agentMessage is a local agent's message to a contact: as kept in
// history here, from which session, and as queued.
type agentMessage struct {
	local   protocol.Message
	session string
	out     outgoing
}

// queueFromAgent keeps an agent's message in history and queues it, then
// commits; a retry of one queued already is answered as first queued.
func queueFromAgent(ctx context.Context, tx *sql.Tx, a agentMessage) (RemoteReplyResult, error) {
	held, found, err := messageRow(ctx, tx, a.out.key)
	if err != nil {
		return RemoteReplyResult{}, err
	}
	if found {
		return a.replay(ctx, tx, held)
	}
	return a.queueNew(ctx, tx)
}

func (a agentMessage) replay(ctx context.Context, tx *sql.Tx, held storedRow) (RemoteReplyResult, error) {
	if err := checkRepeatedDeadline(ctx, tx, held.Cursor, a.local.ExpectedBy); err != nil {
		return RemoteReplyResult{}, err
	}
	if err := sameTags(ctx, tx, a.local); err != nil {
		return RemoteReplyResult{}, err
	}
	queued := []messaging.Row{held.Row}
	if err := withRooms(ctx, tx, queued); err != nil {
		return RemoteReplyResult{}, err
	}
	if queued[0].PersonTagged() { // as first queued, whatever the contact reads now
		a.out.m.Person = queued[0].Person
	}
	r, err := repeatedReply(ctx, tx, held, a.out)
	r.Untagged = hostUntagged(a.local.Mentions, queued[0].Message)
	return r, err
}

func (a agentMessage) queueNew(ctx context.Context, tx *sql.Tx) (RemoteReplyResult, error) {
	advice, err := askAdvice(ctx, tx, a.out.key.contact, a.out.m)
	if err != nil {
		return RemoteReplyResult{}, err
	}
	local := a.local
	local.Durable = false // kept as history: it has no inbox here
	if err := persistMessage(ctx, tx, routedMessage{msg: local, senderSession: a.session}); err != nil {
		return RemoteReplyResult{}, err
	}
	if err := tagHost(ctx, tx, &a.out, local.Mentions); err != nil {
		return RemoteReplyResult{}, err
	}
	row, err := queueIn(ctx, tx, a.out)
	if err != nil {
		return RemoteReplyResult{}, err
	}
	if err := keepRequestDeadline(ctx, tx, row, local); err != nil {
		return RemoteReplyResult{}, err
	}
	return RemoteReplyResult{Row: row, Seq: local.Seq, Advisories: advice, Untagged: hostUntagged(local.Mentions, a.out.m)}, tx.Commit()
}

// repeatedReply answers a reply whose ID is queued already: the same text
// and routing, queued from the same agent's message, is the same reply.
func repeatedReply(ctx context.Context, tx *sql.Tx, held storedRow, o outgoing) (RemoteReplyResult, error) {
	row, err := o.replayedAsk(ctx, tx, held, nil)
	if err != nil {
		return RemoteReplyResult{}, err
	}
	var seq uint64
	var sender string
	err = tx.QueryRowContext(ctx, `SELECT m.seq, m.sender FROM peer_messages pm
    JOIN message_metadata mm ON mm.message_id = pm.local_id JOIN messages m ON m.seq = mm.seq
WHERE pm.cursor = ? AND pm.local_id = ?`, held.Cursor, o.localID).Scan(&seq, &sender)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return RemoteReplyResult{}, messaging.ErrConflict
	case err != nil:
		return RemoteReplyResult{}, err
	case sender != o.m.From:
		return RemoteReplyResult{}, messaging.ErrConflict
	}
	rows := []messaging.Row{row}
	err = withRooms(ctx, tx, rows) // where it went, as when first queued
	return RemoteReplyResult{Row: rows[0], Seq: seq, Repeated: true}, err
}

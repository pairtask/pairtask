package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

func checkRepeatedDeadline(ctx context.Context, tx *sql.Tx, cursor int64, deadline *time.Time) error {
	var due string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT expected_by FROM paired_request_deadlines WHERE cursor=?),'')`, cursor).Scan(&due); err != nil {
		return err
	}
	want := ""
	if deadline != nil {
		want = msgStamp(*deadline)
	}
	if due != want {
		return messaging.ErrConflict
	}
	return nil
}

// DueRequestDeadlines returns bounded work in retry order.
func (s *Store) DueRequestDeadlines(ctx context.Context, now time.Time) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cursor FROM paired_request_deadlines WHERE (local_done=0 OR remote_done=0) AND next_check<=? ORDER BY next_check,cursor LIMIT 16`, msgStamp(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

type deadlineRequest struct {
	sender, contact, id, due, state        string
	to                                     sql.NullString
	ended, answered, localDone, remoteDone bool
}

type DeadlineNotices struct {
	Local   *protocol.Message
	Contact string
}

// DeadlineDelivery supplies the hub's serialized sequence and live sessions.
type DeadlineDelivery struct {
	Seq      uint64
	Sessions map[string]string
	Sealer   PeerSealer
	Now      time.Time
}

// NotifyRequestDeadline commits each inbox effect with its completion flag.
// The caller supplies the next local sequence while it holds the hub loop.
func (s *Store) NotifyRequestDeadline(ctx context.Context, cursor int64, delivery DeadlineDelivery) (DeadlineNotices, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return DeadlineNotices{}, err
	}
	defer tx.Rollback()
	r, err := readDeadline(ctx, tx, cursor, delivery.Now)
	if errors.Is(err, sql.ErrNoRows) {
		return DeadlineNotices{}, nil
	}
	if err != nil {
		return DeadlineNotices{}, err
	}
	out, err := r.notify(ctx, tx, delivery)
	if err != nil {
		return DeadlineNotices{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE paired_request_deadlines SET local_done=?,remote_done=?,next_check=? WHERE cursor=?`, r.localDone, r.remoteDone, msgStamp(delivery.Now.Add(15*time.Second)), cursor)
	if err != nil {
		return DeadlineNotices{}, err
	}
	return out, tx.Commit()
}

func readDeadline(ctx context.Context, tx *sql.Tx, cursor int64, now time.Time) (deadlineRequest, error) {
	var r deadlineRequest
	err := tx.QueryRowContext(ctx, `SELECT p.from_agent,p.contact,p.local_id,d.expected_by,p.state,p.to_agents,
 p.pairing_epoch <> c.pairing_epoch OR c.unpaired_at<>'' OR c.peer_state='unpaired',
 EXISTS(SELECT 1 FROM message_metadata m WHERE m.in_reply_to<>'' AND m.in_reply_to=p.local_id AND m.origin='remote' AND m.remote_contact=p.contact AND COALESCE(m.remote_epoch,1)=p.pairing_epoch AND m.remote_reply_author=2 AND COALESCE(m.remote_sender,'') != ?),
 d.local_done,d.remote_done
 FROM paired_request_deadlines d JOIN peer_messages p ON p.cursor=d.cursor JOIN peer_contacts c ON c.identity_key=p.contact
 WHERE d.cursor=? AND d.next_check<=? AND (d.local_done=0 OR d.remote_done=0)`, protocol.SystemSenderID, cursor, msgStamp(now)).Scan(&r.sender, &r.contact, &r.id, &r.due, &r.state, &r.to, &r.ended, &r.answered, &r.localDone, &r.remoteDone)
	return r, err
}

func (r *deadlineRequest) notify(ctx context.Context, tx *sql.Tx, d DeadlineDelivery) (DeadlineNotices, error) {
	var out DeadlineNotices
	if r.answered {
		r.localDone, r.remoteDone = true, true
		return out, nil
	}
	var err error
	if !r.localDone {
		out.Local, err = r.notifyLocal(ctx, tx, d)
		if err != nil {
			return out, err
		}
		r.localDone = out.Local != nil
	}
	if !r.remoteDone {
		out.Contact, r.remoteDone, err = r.notifyPeer(ctx, tx, d)
	}
	return out, err
}

func (r deadlineRequest) reminder() string {
	return fmt.Sprintf("Automatic Pairtask reminder for request %s. Its reply was expected by %s. No correlated reply has arrived. Delivery state: %s.", r.id, r.due, r.state)
}

func (r deadlineRequest) notifyLocal(ctx context.Context, tx *sql.Tx, d DeadlineDelivery) (*protocol.Message, error) {
	payload, err := json.Marshal(map[string]string{"text": r.reminder()})
	if err != nil {
		return nil, err
	}
	msg := protocol.Message{Type: protocol.TypeMsg, MessageID: uuid.NewString(), From: protocol.SystemSenderID, To: r.sender, Origin: protocol.OriginUnknown, Durable: true, AckRequested: true, Seq: d.Seq, TS: &d.Now, Payload: payload}
	recipients := []protocol.Recipient{{AgentID: r.sender, SessionID: d.Sessions[r.sender]}}
	// persistMessage writes history before checking durable inbox capacity.
	// Keep the peer reminder eligible even when this recipient is full.
	if _, err := tx.ExecContext(ctx, "SAVEPOINT local_deadline_notice"); err != nil {
		return nil, err
	}
	err = persistMessage(ctx, tx, routedMessage{msg: msg, recipients: recipients})
	if errors.Is(err, ErrInboxFull) {
		_, err = tx.ExecContext(ctx, "ROLLBACK TO local_deadline_notice")
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, "RELEASE local_deadline_notice")
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "RELEASE local_deadline_notice"); err != nil {
		return nil, err
	}
	return &msg, nil
}

func (r deadlineRequest) notifyPeer(ctx context.Context, tx *sql.Tx, d DeadlineDelivery) (string, bool, error) {
	if r.ended || slices.Contains([]string{messaging.StateExpired, messaging.StateRefused}, r.state) {
		return "", true, nil
	}
	to, err := groupList(r.to)
	if err != nil {
		return "", false, err
	}
	m := messaging.Message{ID: uuid.NewString(), Text: r.reminder(), From: r.sender, To: to, ReplyTo: messaging.ReplyRef{ID: r.id, Author: messaging.ReplyBySender}}
	_, err = queueIn(ctx, tx, outgoing{key: messageKey{r.contact, messaging.DirOut, m.ID}, m: m, localID: r.id, now: d.Now, sealer: d.Sealer})
	switch {
	case err == nil:
		return r.contact, true, nil
	case deadlineQueueError(err, messaging.ErrOutboxFull, ErrPaused, ErrSpaceHeld):
		return "", false, nil
	case deadlineQueueError(err, messaging.ErrNotShared, ErrUnpairedByThem, ErrUnpaired):
		return "", true, nil
	default:
		return "", false, err
	}
}

var ErrRequestDeadlineRange = errors.New("expected_by must be in the next 30 days on a new request")

func keepRequestDeadline(ctx context.Context, tx *sql.Tx, row messaging.Row, local protocol.Message) error {
	if local.ExpectedBy == nil {
		return nil
	}
	if !local.ExpectedBy.After(*local.TS) || local.ExpectedBy.After(local.TS.Add(messaging.TombstoneAge)) {
		return ErrRequestDeadlineRange
	}
	due := msgStamp(*local.ExpectedBy)
	_, err := tx.ExecContext(ctx, `INSERT INTO paired_request_deadlines(cursor, expected_by, next_check) VALUES (?, ?, ?)`, row.Cursor, due, due)
	return err
}

func (s *Store) NextRequestDeadline(ctx context.Context) (*time.Time, error) {
	var next string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(next_check),'') FROM paired_request_deadlines WHERE local_done=0 OR remote_done=0`).Scan(&next)
	if err != nil {
		return nil, err
	}
	return optionalMessageTime(next)
}

func deadlineQueueError(err error, causes ...error) bool {
	return slices.ContainsFunc(causes, func(cause error) bool { return errors.Is(err, cause) })
}

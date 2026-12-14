package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

var ErrPersonKeyChanged = errors.New("pairing or person key state changed, refresh before continuing")

// PersonKeys reads or changes a single current pairing. The expected
// state, resulting view and accepted audit all share one transaction.
func (s *Store) PersonKeys(ctx context.Context, m protocol.Message, auditID int64) (protocol.PersonKeys, error) {
	var view protocol.PersonKeys
	if err := protocol.ValidatePersonKey(m); err != nil {
		return view, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return view, err
	}
	defer tx.Rollback()
	view.Contact = m.ContactKey
	err = tx.QueryRowContext(ctx, `SELECT pairing_epoch FROM peer_contacts c WHERE c.identity_key=?1 AND c.unpaired_at='' AND `+pairingConfirmed, m.ContactKey).Scan(&view.Pairing)
	if errors.Is(err, sql.ErrNoRows) {
		return view, ErrPersonKeyChanged
	}
	if err != nil {
		return view, err
	}
	if m.ContactOp != protocol.ContactOpPersonKeys {
		if m.ContactEpoch != view.Pairing {
			return view, ErrPersonKeyChanged
		}
		if err := changeKey(ctx, tx, m); err != nil {
			return view, err
		}
		if err := finishAudit(ctx, tx, auditID, AuditOutcome{Result: AuditAccepted, Detail: m.ContactText}); err != nil {
			return view, err
		}
	}
	view.Keys, err = readKeys(ctx, tx, view)
	if err != nil {
		return view, err
	}
	return view, tx.Commit()
}

const personKeyRows = `SELECT k.key_id, COALESCE(r.approved,0), COALESCE(r.approved,0) AND m.key_id IS NOT NULL,
 COALESCE(r.approved,0) AND COALESCE(m.tasks_since,'')!=''
 FROM peer_person_keys k
 LEFT JOIN signing_roots r ON r.key_id=k.key_id AND r.person=1 AND r.workspace=k.contact
 LEFT JOIN local_person_marks m ON m.contact=k.contact AND m.key_id=k.key_id AND m.pairing_epoch=?2
 WHERE k.contact=?1`

func readKeys(ctx context.Context, tx *sql.Tx, v protocol.PersonKeys) ([]protocol.PersonKey, error) {
	rows, err := tx.QueryContext(ctx, personKeyRows+" ORDER BY k.first_seen,k.key_id", v.Contact, v.Pairing)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []protocol.PersonKey{}
	for rows.Next() {
		var k protocol.PersonKey
		if err := rows.Scan(&k.KeyID, &k.Accepted, &k.Self, &k.Tasks); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

func changeKey(ctx context.Context, tx *sql.Tx, m protocol.Message) error {
	var k protocol.PersonKey
	err := tx.QueryRowContext(ctx, personKeyRows+" AND k.key_id=?3", m.ContactKey, m.ContactEpoch, m.ContactText).Scan(&k.KeyID, &k.Accepted, &k.Self, &k.Tasks)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoSuchPersonKey
	}
	if err != nil {
		return err
	}
	now := time.Now()
	switch {
	case m.ContactOp == protocol.ContactOpPinPerson && !k.Accepted:
		return pinRoot(ctx, tx, protocol.SigningRoot{KeyID: k.KeyID, Person: true, Workspace: m.ContactKey, Approved: true}, now)
	case m.ContactOp == protocol.ContactOpMarkSelf && k.Accepted && !k.Self:
		_, err = tx.ExecContext(ctx, `INSERT INTO local_person_marks(contact,key_id,pairing_epoch,marked_at) VALUES (?,?,?,?)`, m.ContactKey, k.KeyID, m.ContactEpoch, stamp(now))
		return err
	case m.ContactOp == protocol.ContactOpAllowTasks && k.Self && !k.Tasks:
		return taskSetting(ctx, tx, m, msgStamp(now))
	case m.ContactOp == protocol.ContactOpDenyTasks && k.Tasks:
		return taskSetting(ctx, tx, m, "")
	case m.ContactOp == protocol.ContactOpRemovePerson && k.Accepted:
		if _, err = tx.ExecContext(ctx, `UPDATE signing_roots SET approved=0 WHERE person=1 AND workspace=? AND key_id=?`, m.ContactKey, k.KeyID); err != nil {
			return err
		}
	case m.ContactOp == protocol.ContactOpClearSelf && k.Self:
	default:
		return ErrPersonKeyChanged
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM local_person_marks WHERE contact=? AND key_id=?`, m.ContactKey, k.KeyID)
	return err
}

func taskSetting(ctx context.Context, tx *sql.Tx, m protocol.Message, since string) error {
	_, err := tx.ExecContext(ctx, `UPDATE local_person_marks SET tasks_since=? WHERE contact=? AND key_id=? AND pairing_epoch=?`, since, m.ContactKey, m.ContactText, m.ContactEpoch)
	return err
}

// DeliveryRoot reads the local decision now, including on durable replay.
// The import must belong to this exact pairing. A root from the welcome
// can be stale by the time the agent receives a message.
func (s *Store) DeliveryRoot(ctx context.Context, msg protocol.Message, key string) (protocol.SigningRoot, error) {
	r := protocol.SigningRoot{KeyID: key, Person: true, Workspace: msg.Remote.Contact}
	var since, tasks string
	err := s.db.QueryRowContext(ctx, `SELECT r.approved,COALESCE(m.marked_at,''),
 CASE WHEN c.paused_at='' AND c.space_held_since='' AND i.staged_at>m.tasks_since THEN m.tasks_since ELSE '' END
 FROM remote_imports i JOIN peer_contacts c ON i.contact=c.identity_key AND i.pairing_epoch=c.pairing_epoch
 JOIN signing_roots r ON r.workspace=i.contact AND r.person=1 AND r.key_id=?4
 LEFT JOIN local_person_marks m ON m.contact=i.contact AND m.pairing_epoch=i.pairing_epoch AND m.key_id=r.key_id
 WHERE i.contact=?1 AND i.local_id=?2 AND i.remote_id=?3 AND c.unpaired_at='' AND `+pairingConfirmed,
		r.Workspace, msg.MessageID, msg.Remote.MessageID, key).Scan(&r.Approved, &since, &tasks)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	if err == nil && r.Approved && msg.Remote.Author == "" {
		r.SelfSince = since
		r.TasksSince = tasks
	}
	return r, err
}

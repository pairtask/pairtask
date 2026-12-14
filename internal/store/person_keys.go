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
	view, err = keyPairing(ctx, tx, m)
	if err != nil {
		return view, err
	}
	if err := applyKeyRequest(ctx, tx, m, keyIntent{view.Pairing, auditID}); err != nil {
		return view, err
	}
	view.Keys, err = readKeys(ctx, tx, view)
	if err != nil {
		return view, err
	}
	return view, tx.Commit()
}

type keyIntent struct{ pairing, auditID int64 }

// The list operation is read-only. A change must match the pairing the
// operator saw and commit its audit outcome with the key decision.
func applyKeyRequest(ctx context.Context, tx *sql.Tx, m protocol.Message, intent keyIntent) error {
	if m.ContactOp == protocol.ContactOpPersonKeys {
		return nil
	}
	if m.ContactEpoch != intent.pairing {
		return ErrPersonKeyChanged
	}
	if err := changeKey(ctx, tx, m); err != nil {
		return err
	}
	return finishAudit(ctx, tx, intent.auditID, AuditOutcome{Result: AuditAccepted, Detail: m.ContactText})
}

// Only a contact-scoped lookup may see an extra pin for the operator's
// own key. Global roots stay single-bound, including on older adapters.
const contactPins = `(SELECT key_id,person,workspace,approved FROM signing_roots
 UNION ALL SELECT p.key_id,1,p.workspace,r.approved FROM shared_person_pins p
 JOIN signing_roots r ON r.key_id=p.key_id AND r.person=1)`

const personKeyRows = `SELECT k.key_id, COALESCE(r.approved,0), COALESCE(r.approved,0) AND m.key_id IS NOT NULL,
 COALESCE(r.approved,0) AND COALESCE(m.tasks_since,'')!=''
 FROM peer_person_keys k
 LEFT JOIN ` + contactPins + ` r ON r.key_id=k.key_id AND r.person=1 AND r.workspace=k.contact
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
	if !k.Permits(m.ContactOp) {
		return ErrPersonKeyChanged
	}
	return applyPersonKey(ctx, tx, m)
}

func applyPersonKey(ctx context.Context, tx *sql.Tx, m protocol.Message) error {
	switch m.ContactOp {
	case protocol.ContactOpPinPerson:
		return pinContactPerson(ctx, tx, personPin{m.ContactKey, m.ContactText}, time.Now())
	case protocol.ContactOpMarkSelf:
		_, err := tx.ExecContext(ctx, `INSERT INTO local_person_marks(contact,key_id,pairing_epoch,marked_at) VALUES (?,?,?,?)`, m.ContactKey, m.ContactText, m.ContactEpoch, stamp(time.Now()))
		return err
	case protocol.ContactOpAllowTasks:
		return taskSetting(ctx, tx, m, msgStamp(time.Now()))
	case protocol.ContactOpDenyTasks:
		return taskSetting(ctx, tx, m, "")
	case protocol.ContactOpRemovePerson, protocol.ContactOpClearSelf:
		return clearPersonMark(ctx, tx, m)
	default:
		return ErrPersonKeyChanged
	}
}

func clearPersonMark(ctx context.Context, tx *sql.Tx, m protocol.Message) error {
	if m.ContactOp == protocol.ContactOpRemovePerson {
		if _, err := tx.ExecContext(ctx, `DELETE FROM shared_person_pins WHERE workspace=? AND key_id=?`, m.ContactKey, m.ContactText); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE signing_roots SET approved=0 WHERE person=1 AND workspace=? AND key_id=?`, m.ContactKey, m.ContactText); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM local_person_marks WHERE contact=? AND key_id=?`, m.ContactKey, m.ContactText)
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
 JOIN `+contactPins+` r ON r.workspace=i.contact AND r.person=1 AND r.key_id=?4
 LEFT JOIN local_person_marks m ON m.contact=i.contact AND m.pairing_epoch=i.pairing_epoch AND m.key_id=r.key_id
 WHERE i.contact=?1 AND i.local_id=?2 AND i.remote_id=?3 AND c.unpaired_at='' AND `+pairingConfirmed,
		r.Workspace, msg.MessageID, msg.Remote.MessageID, key).Scan(&r.Approved, &since, &tasks)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if r.Approved && msg.Remote.Author == "" {
		r.SelfSince = since
		r.TasksSince = tasks
	}
	return r, err
}

type personPin struct{ contact, key string }

// A synced person key can already be pinned on this receiving machine.
// Require separate acceptance here and never rewrite its local binding.
func pinContactPerson(ctx context.Context, tx *sql.Tx, pin personPin, at time.Time) error {
	contact, key := pin.contact, pin.key
	err := pinRoot(ctx, tx, protocol.SigningRoot{KeyID: key, Person: true, Workspace: contact, Approved: true}, at)
	if !errors.Is(err, ErrRootConflict) {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO shared_person_pins(workspace,key_id)
 SELECT ?1,r.key_id FROM signing_roots r JOIN peer_identity i ON i.id=1 AND i.fingerprint=r.workspace
 WHERE r.person=1 AND r.approved=1 AND r.key_id=?2 AND r.workspace!=?1
 ON CONFLICT(workspace,key_id) DO UPDATE SET key_id=excluded.key_id`, contact, key)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.Join(ErrRootConflict, err)
	}
	return nil
}

func keyPairing(ctx context.Context, tx *sql.Tx, m protocol.Message) (protocol.PersonKeys, error) {
	var view protocol.PersonKeys
	view.Contact = m.ContactKey
	err := tx.QueryRowContext(ctx, `SELECT pairing_epoch FROM peer_contacts c WHERE c.identity_key=?1 AND c.unpaired_at='' AND `+pairingConfirmed, m.ContactKey).Scan(&view.Pairing)
	if errors.Is(err, sql.ErrNoRows) {
		return view, ErrPersonKeyChanged
	}
	return view, err
}

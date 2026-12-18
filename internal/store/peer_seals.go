package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

// Seals across pairing links (#115). A message to or from a contact keeps
// its sender's seal beside it, in its own tables so released ones keep
// their shape. The receiving side verifies every inbound seal against the
// keys it pinned for that contact (its workspace key while paired, and the
// person keys its operator accepted for it) and refuses one that doesn't
// hold or doesn't sign exactly this message from this contact to this
// side. A person key it hasn't accepted is recorded as pending, for the
// operator to accept or not; it is never trusted on first sight.

const peerSealsSchema = `
CREATE TABLE IF NOT EXISTS peer_message_seals (
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    direction     TEXT NOT NULL,
    message_id    TEXT NOT NULL,
    seal          BLOB NOT NULL,
    downgraded    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (contact, pairing_epoch, direction, message_id)
);
CREATE TABLE IF NOT EXISTS peer_seal_policy (
    contact TEXT PRIMARY KEY,
    require INTEGER NOT NULL,
    set_at  TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS shared_person_pins (
    workspace TEXT NOT NULL,
    key_id TEXT NOT NULL,
    PRIMARY KEY (workspace,key_id)
);
CREATE TABLE IF NOT EXISTS local_person_marks (
 contact TEXT NOT NULL, key_id TEXT NOT NULL, pairing_epoch INTEGER NOT NULL, marked_at TEXT NOT NULL,
 tasks_since TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(contact,key_id)
);
CREATE TABLE IF NOT EXISTS peer_person_keys (
    contact    TEXT NOT NULL,
    key_id     TEXT NOT NULL,
    first_seen TEXT NOT NULL,
    PRIMARY KEY (contact, key_id)
);
CREATE TABLE IF NOT EXISTS peer_seal_seen (
    contact  TEXT PRIMARY KEY,
    first_at TEXT NOT NULL
);
`

// PeerSealer seals a new outbound message from an agent, once its
// sequence and time are fixed: the workspace's broker attesting the agent.
type PeerSealer func(contact string, m messaging.Message) []byte

// A seal is kept per pairing (#276), like the message it belongs to: after
// a repair the same ID names another message, with its own seal.
const currentSealWhere = `contact = ?1 AND pairing_epoch = ` + currentEpochOf1 + ` AND direction = ?2 AND message_id = ?3`

// keepSeal stores a message's seal beside it, in the contact's current
// pairing; the same message again with another seal is a conflict, and
// none keeps whatever is stored.
func keepSeal(ctx context.Context, tx *sql.Tx, key messageKey, seal []byte) error {
	return keepSeals(ctx, tx, key, seal, nil)
}

// keepSeals keeps a message's seal and, for a relayed copy, its author's
// original seal beside it (#662); the same message again must bring the
// same two.
func keepSeals(ctx context.Context, tx *sql.Tx, key messageKey, seal, origin []byte) error {
	if len(seal) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO peer_message_seals (contact, pairing_epoch, direction, message_id, seal, origin)
		VALUES (?1, `+currentEpochOf1+`, ?2, ?3, ?4, ?5) ON CONFLICT DO NOTHING`, key.contact, key.direction, key.id, seal, nilIfEmpty(origin)); err != nil {
		return err
	}
	held, heldOrigin, err := currentSeals(ctx, tx, key)
	if err != nil {
		return err
	}
	if !slices.Equal(held, seal) || !slices.Equal(heldOrigin, origin) {
		return fmt.Errorf("%w: the same message with another seal", messaging.ErrConflict)
	}
	return nil
}

// nilIfEmpty stores no bytes as NULL.
func nilIfEmpty(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

// currentSeals are the seal and original seal kept for key in the
// contact's current pairing, nil for none.
func currentSeals(ctx context.Context, q rowQuerier, key messageKey) (seal, origin []byte, err error) {
	err = q.QueryRowContext(ctx, `SELECT seal, origin FROM peer_message_seals WHERE `+currentSealWhere, key.contact, key.direction, key.id).Scan(&seal, &origin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	return seal, origin, err
}

// currentSeal is the seal kept for key in the contact's current pairing,
// nil for none.
func currentSeal(ctx context.Context, q rowQuerier, key messageKey) ([]byte, error) {
	var seal []byte
	err := q.QueryRowContext(ctx, `SELECT seal FROM peer_message_seals WHERE `+currentSealWhere, key.contact, key.direction, key.id).Scan(&seal)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return seal, err
}

// epochOf is a stored pairing epoch, the legacy 0 being 1.
func epochOf(epoch int64) int64 { return max(epoch, 1) }

// withSeals gives rows their seals, each from its own pairing, and whether
// an outbound one's seal didn't travel.
func withSeals(ctx context.Context, q rowQuerier, rows []messaging.Row) error {
	for i := range rows {
		r := &rows[i]
		err := q.QueryRowContext(ctx, `SELECT seal, downgraded, origin FROM peer_message_seals WHERE contact = ? AND pairing_epoch = ? AND direction = ? AND message_id = ?`,
			r.Contact, epochOf(r.PairingEpoch), r.Direction, r.ID).Scan(&r.Seal, &r.SealDowngraded, &r.Origin)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return nil
}

// SealDowngraded records that an outbound message's seal didn't travel:
// the contact's version predates seals.
func (p *PeerMessages) SealDowngraded(ctx context.Context, contact, id string) error {
	_, err := p.db.ExecContext(ctx, `UPDATE peer_message_seals SET downgraded = 1 WHERE `+currentSealWhere, contact, messaging.DirOut, id)
	return err
}

// sealRefuses checks an inbound message's seal, when it has one: refused
// when it doesn't hold or doesn't bind this message, this contact and this
// side; a person key not accepted for the contact is recorded as pending.
func sealRefuses(ctx context.Context, tx *sql.Tx, contact string, m messaging.Message) (bool, error) {
	if len(m.Seal) == 0 {
		return m.Review != nil, nil // a review request is bound by its seal, whatever require_seals says (#682)
	}
	seal, err := signing.ParseSeal(m.Seal)
	if err != nil {
		return true, nil
	}
	check, err := sealCheckFor(ctx, tx, contact)
	if err != nil {
		return false, err
	}
	if check.own == "" {
		return true, nil // a side without an identity can't be addressed
	}
	// A root that belongs to a lineage held here is judged by identity,
	// never by the per-workspace rule below (#392).
	h, held, err := heldForSeal(ctx, tx, seal)
	if err != nil {
		return false, err
	}
	if held {
		return admitByIdentity(ctx, tx, sealedMessage{contact, check.own, m, seal}, h)
	}
	return workspaceSealRefuses(ctx, tx, sealedMessage{contact, check.own, m, seal}, check.roots)
}

// workspaceSealRefuses is today's per-workspace rule, for a seal whose root
// belongs to no held lineage.
func workspaceSealRefuses(ctx context.Context, tx *sql.Tx, s sealedMessage, roots signing.Roots) (bool, error) {
	contact, m, seal := s.contact, s.m, s.seal
	check := sealCheck{own: s.own, roots: roots}
	result := signing.Verify(&seal, check.roots, time.Now())
	if result.State == signing.Invalid || !sealBinds(seal, contact, check.own, m) {
		return true, nil
	}
	if !unacceptedPerson(result) {
		return false, nil
	}
	return false, notePersonKey(ctx, tx, contact, seal.Chain[0].Issuer)
}

// unacceptedPerson: an operator's seal under a person key not accepted
// for this contact.
func unacceptedPerson(r signing.Result) bool {
	return r.State == signing.Unverified && r.Signer != nil && r.Signer.Basis == signing.BasisPerson
}

// sealCheck is what a contact's seals are checked against here: this
// side's identity key ("" without one) and the contact's roots.
type sealCheck struct {
	own   string
	roots signing.Roots
}

func sealCheckFor(ctx context.Context, tx *sql.Tx, contact string) (sealCheck, error) {
	own, known, err := ownIdentity(ctx, tx)
	if err != nil || !known {
		return sealCheck{}, err
	}
	roots, err := contactRoots(ctx, tx, contact)
	return sealCheck{own: own, roots: roots}, err
}

// sealBinds: the seal signs this message from this contact, to exactly the
// recipients and reply the frame names.
func sealBinds(seal signing.Seal, contact, own string, m messaging.Message) bool {
	link, frame := sealFrameFor(contact, own, m, seal)
	return link.Binds(seal.Header) && seal.Matches(frame) == nil
}

// ownIdentity is this workspace's identity key, once it has one.
func ownIdentity(ctx context.Context, q rowQuerier) (string, bool, error) {
	var fp string
	err := q.QueryRowContext(ctx, `SELECT fingerprint FROM peer_identity WHERE id = 1`).Scan(&fp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return fp, err == nil, err
}

// contactRoots are the keys a contact's seals verify against here: its
// workspace key, and the person keys pinned for it.
func contactRoots(ctx context.Context, tx *sql.Tx, contact string) (signing.Roots, error) {
	rows, err := tx.QueryContext(ctx, `SELECT key_id, person, workspace, approved FROM `+contactPins+` WHERE workspace = ?`, contact)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roots := []protocol.SigningRoot{{KeyID: contact, Workspace: contact, Approved: true}}
	for rows.Next() {
		var r protocol.SigningRoot
		if err := rows.Scan(&r.KeyID, &r.Person, &r.Workspace, &r.Approved); err != nil {
			return nil, err
		}
		roots = append(roots, r)
	}
	return protocol.RootsOf(roots), rows.Err()
}

// notePersonKey records a person key the contact signed with that this
// side hasn't accepted.
func notePersonKey(ctx context.Context, tx *sql.Tx, contact, keyID string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO peer_person_keys (contact, key_id, first_seen) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
		contact, keyID, stamp(time.Now()))
	return err
}

// PendingPersonKeys are the person keys a contact signed with that its
// operator hasn't accepted here, oldest first.
func (p *PeerMessages) PendingPersonKeys(ctx context.Context, contact string) ([]string, error) {
	return queryStrings(ctx, p.db, `SELECT key_id FROM peer_person_keys k WHERE contact = ?1
		AND NOT EXISTS (SELECT 1 FROM `+contactPins+` r WHERE r.key_id = k.key_id AND r.workspace = ?1 AND r.approved)
		ORDER BY first_seen, key_id`, contact)
}

// ErrNoSuchPersonKey: the contact never signed with that key here.
var ErrNoSuchPersonKey = errors.New("store: no pending person key for that contact")

// AcceptPersonKey is the operator's acceptance of a contact's person key:
// one the contact signed with here, pinned for that contact alone.
func (s *Store) AcceptPersonKey(ctx context.Context, contact, keyID string, at time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var seen int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM peer_person_keys WHERE contact = ? AND key_id = ?`, contact, keyID).Scan(&seen); err != nil {
		return err
	}
	if seen == 0 {
		return ErrNoSuchPersonKey
	}
	if err := pinContactPerson(ctx, tx, personPin{contact, keyID}, at); err != nil {
		return err
	}
	return tx.Commit()
}

// sealReplay is a replayed message's key and the seal it came with.
type sealReplay struct {
	key  messageKey
	seal []byte
}

// replayedSeal checks a replay's seal against the one stored: another
// non-empty seal for the same message is a conflict; a message stored
// unsigned stays so.
func replayedSeal(ctx context.Context, tx *sql.Tx, r sealReplay, answer messaging.Answer) (messaging.Answer, bool, error) {
	if !answer.Stored || len(r.seal) == 0 {
		return answer, true, nil
	}
	held, err := currentSeal(ctx, tx, r.key)
	switch {
	case err != nil:
		return messaging.Answer{}, true, err
	case held != nil && !slices.Equal(held, r.seal):
		return refused(messaging.ReasonConflict), true, nil
	}
	return answer, true, nil
}

// sealText is an import's seal, from the pairing it was staged under, as
// a frame carries it (base64); "" for none.
func sealText(ctx context.Context, tx *sql.Tx, imp RemoteImport) (string, error) {
	var seal []byte
	err := tx.QueryRowContext(ctx, `SELECT seal FROM peer_message_seals WHERE contact = ? AND pairing_epoch = ? AND direction = ? AND message_id = ?`,
		imp.Contact, epochOf(imp.Epoch), messaging.DirIn, imp.RemoteID).Scan(&seal)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return base64.StdEncoding.EncodeToString(seal), err
}

// ContactSigningRoots are the workspace keys of the contacts this side is
// paired with, confirmed and not unpaired: each attests its own agents'
// messages here. A paused contact keeps its root, so what it sent before
// still verifies.
func (s *Store) ContactSigningRoots(ctx context.Context) ([]protocol.SigningRoot, error) {
	keys, err := queryStrings(ctx, s.db, `SELECT identity_key FROM peer_contacts WHERE unpaired_at = '' ORDER BY identity_key`)
	if err != nil {
		return nil, err
	}
	roots := make([]protocol.SigningRoot, 0, len(keys))
	for _, key := range keys {
		confirmed, err := confirmedContact(ctx, s.db, contactKey(key))
		if err != nil {
			return nil, err
		}
		if confirmed {
			roots = append(roots, protocol.SigningRoot{KeyID: key, Workspace: key, Approved: true})
		}
	}
	return roots, nil
}

// SetRequireSeals is the operator's choice for a contact: refuse its
// unsigned messages, or take them marked unsigned (the default).
func (s *Store) SetRequireSeals(ctx context.Context, contact string, require bool, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO peer_seal_policy (contact, require, set_at) VALUES (?, ?, ?)
		ON CONFLICT(contact) DO UPDATE SET require = excluded.require, set_at = excluded.set_at`, contact, require, stamp(at))
	return err
}

// RequiresSeals: this side refuses the contact's unsigned messages.
func (p *PeerMessages) RequiresSeals(ctx context.Context, contact string) (bool, error) {
	return requiresSeals(ctx, p.db, contact)
}

func requiresSeals(ctx context.Context, q rowQuerier, contact string) (bool, error) {
	var require bool
	err := q.QueryRowContext(ctx, `SELECT require FROM peer_seal_policy WHERE contact = ?`, contact).Scan(&require)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return require, err
}

// unsignedRefused refuses an unsigned message from a contact this side
// requires signed. At a version with seals it is refused as unsigned.
// Below that, a contact that never signed is still waiting to update: its
// message is taken, marked unsigned; one that signed before has gone back,
// and is refused as invalid, the reason its version knows.
func unsignedRefused(ctx context.Context, tx *sql.Tx, in inboundRow) (messaging.Answer, bool, error) {
	if len(in.m.Seal) > 0 {
		return messaging.Answer{}, false, nil
	}
	require, err := requiresSeals(ctx, tx, in.key.contact)
	if err != nil || !require {
		return messaging.Answer{}, false, err
	}
	if in.version == 0 || in.version >= int(messaging.SealVersion) {
		return refused(messaging.ReasonUnsigned), true, nil
	}
	signed, err := sealsSeen(ctx, tx, in.key.contact)
	if err != nil || !signed {
		return messaging.Answer{}, false, err
	}
	return refused(messaging.ReasonInvalid), true, nil
}

// noteSealsSeen marks a contact as having agreed a version with seals: a
// later session below it is a step back, never a contact still to update.
func noteSealsSeen(ctx context.Context, tx *sql.Tx, contact string, v byte) error {
	if v < messaging.SealVersion {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO peer_seal_seen (contact, first_at) VALUES (?, ?) ON CONFLICT DO NOTHING`,
		contact, msgStamp(time.Now()))
	return err
}

// sealsSeen: a session with the contact once agreed a version with seals.
func sealsSeen(ctx context.Context, q rowQuerier, contact string) (bool, error) {
	var seen bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM peer_seal_seen WHERE contact = ?)`, contact).Scan(&seen)
	return seen, err
}

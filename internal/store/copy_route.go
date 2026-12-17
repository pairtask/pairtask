package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

// Room copies' routes (#662): a copy of a paired workspace's room post
// reaches an agent here with the author's own seal and the route its
// relay signed, so the agent checks both itself. Both come from what was
// kept when the copy arrived, never from the copy's display fields.

// withCopyRoute gives msg, a delivery of a remote room copy, its author's
// seal and its route; any other message is left as it is.
func withCopyRoute(ctx context.Context, q rowQuerier, msg *protocol.Message) error {
	r := msg.Remote
	if r == nil || r.Room == "" || r.MessageID == "" {
		return nil
	}
	key := messageKey{r.Contact, messaging.DirIn, r.MessageID}
	seal, origin, err := currentSeals(ctx, q, key)
	if err != nil || !relaySealed(seal) {
		return err
	}
	row, ok, err := messageRow(ctx, q, key)
	if err != nil || !ok {
		return err
	}
	rows := []messaging.Row{row.Row}
	if err := withRooms(ctx, q, rows); err != nil {
		return err
	}
	m := rows[0].Message
	if len(origin) > 0 {
		r.Origin = base64.StdEncoding.EncodeToString(origin)
	}
	r.Route = &protocol.RemoteRoute{To: m.To, Assigned: m.Assigned, Operator: m.Operator, Author: m.Author, Person: m.Person}
	return nil
}

// ErrPeerTooOld refuses a relay's copy for a workspace whose pairtask
// can't carry its author's seal (#662): it would arrive unsigned, so it
// never goes; its members there miss the post until they update.
var ErrPeerTooOld = errors.New("peer_too_old: that workspace's pairtask is too old to receive signed messages")

// copiesCarriedTo: the contact's version, when known, carries original
// seals.
func copiesCarriedTo(ctx context.Context, tx *sql.Tx, contact string) error {
	var version int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(peer_version, 0) FROM peer_contacts WHERE identity_key = ?`, contact).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if version > 0 && version < int(messaging.CopySealVersion) {
		return ErrPeerTooOld
	}
	return nil
}

// copiesCarried refuses, at queueing, a relay's copy for a contact whose
// version can't carry its author's seal.
func copiesCarried(ctx context.Context, tx *sql.Tx, o outgoing) error {
	if !protocol.RelayedCopy(o.m) {
		return nil
	}
	return copiesCarriedTo(ctx, tx, o.key.contact)
}

// endUncarriedCopies ends, for a session at a version before original
// seals, the contact's queued relay copies: refused for good, never sent
// without their author's seal.
func endUncarriedCopies(ctx context.Context, tx *sql.Tx, s refsSession) error {
	if s.version == 0 || s.version >= messaging.CopySealVersion {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE peer_messages SET state = 'refused', class = ?2, reason = ?3
WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND direction = 'out' AND state = 'queued'
    AND COALESCE(from_agent, '') = '' AND EXISTS (SELECT 1 FROM peer_message_rooms r WHERE r.contact = peer_messages.contact
        AND r.pairing_epoch = peer_messages.pairing_epoch AND r.direction = 'out' AND r.message_id = peer_messages.message_id)`,
		s.contact, messaging.Terminal, messaging.ReasonPeerTooOld)
	return err
}

// KeepsOrigins: this store keeps relayed copies' original seals, so it
// speaks CopySealVersion.
func (p *PeerMessages) KeepsOrigins() bool { return true }

// relaySealed: the seal is a relay's, which a copy's route goes with.
func relaySealed(seal []byte) bool {
	parsed, err := signing.ParseSeal(seal)
	return err == nil && parsed.Header.SenderKind == signing.SenderRelay
}

// sealsCarried refuses, at queueing, a signed message for a contact whose
// known version predates seals: it would arrive with its seal stripped,
// and nothing goes out unsigned (#662).
func sealsCarried(ctx context.Context, tx *sql.Tx, contact string, m messaging.Message) error {
	if len(m.Seal) == 0 && m.From != messaging.SystemSender { // pairtask's own notices count as signed: they always are where a key is
		return nil
	}
	var version int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(peer_version, 0) FROM peer_contacts WHERE identity_key = ?`, contact).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if version > 0 && version < int(messaging.SealVersion) {
		return ErrPeerTooOld
	}
	return nil
}

// endUnsealed ends, for a session at a version before seals, every queued
// signed message to the contact, and pairtask's own notices: refused for
// good, never sent with a seal stripped.
func endUnsealed(ctx context.Context, tx *sql.Tx, s refsSession) error {
	if s.version == 0 || s.version >= messaging.SealVersion {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE peer_messages SET state = 'refused', class = ?2, reason = ?3
WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND direction = 'out' AND state = 'queued'
    AND (COALESCE(from_agent, '') = ?4 OR EXISTS (SELECT 1 FROM peer_message_seals x WHERE x.contact = peer_messages.contact
        AND x.pairing_epoch = peer_messages.pairing_epoch AND x.direction = 'out' AND x.message_id = peer_messages.message_id))`,
		s.contact, messaging.Terminal, messaging.ReasonPeerTooOld, messaging.SystemSender)
	return err
}

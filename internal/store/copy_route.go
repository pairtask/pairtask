package store

import (
	"context"
	"slices"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"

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
	key, ok := copyKey(msg.Remote)
	if !ok {
		return nil
	}
	seal, origin, err := currentSeals(ctx, q, key)
	if err != nil || !relaySealed(seal) {
		return err
	}
	route, err := routeOf(ctx, q, key)
	if err != nil || route == nil {
		return err
	}
	if len(origin) > 0 {
		msg.Remote.Origin = base64.StdEncoding.EncodeToString(origin)
	}
	msg.Remote.Route = route
	return nil
}

// copyKey is the kept message a remote room copy is, if it is one.
func copyKey(r *protocol.Remote) (messageKey, bool) {
	if r == nil || r.Room == "" {
		return messageKey{}, false
	}
	return messageKey{r.Contact, messaging.DirIn, r.MessageID}, r.MessageID != ""
}

// routeOf is the route a kept copy's relay signed: its recipients, room
// author, assignees and person; nil when the copy isn't kept.
func routeOf(ctx context.Context, q rowQuerier, key messageKey) (*protocol.RemoteRoute, error) {
	row, ok, err := messageRow(ctx, q, key)
	if err != nil || !ok {
		return nil, err
	}
	rows := []messaging.Row{row.Row}
	if err := withRooms(ctx, q, rows); err != nil {
		return nil, err
	}
	m := rows[0].Message
	return &protocol.RemoteRoute{To: m.To, Assigned: m.Assigned, Operator: m.Operator, Author: m.Author, Person: m.Person}, nil
}

// ErrPeerTooOld refuses a relay's copy for a workspace whose pairtask
// can't carry its author's seal (#662): it would arrive unsigned, so it
// never goes; its members there miss the post until they update.
var ErrPeerTooOld = errors.New("peer_too_old: that workspace's pairtask is too old to receive signed messages")

// copiesCarriedTo: the contact's version, when known, carries original
// seals.
func copiesCarriedTo(ctx context.Context, tx *sql.Tx, contact string) error {
	return versionCarries(ctx, tx, contact, messaging.CopySealVersion)
}

// versionCarries is ErrPeerTooOld when the contact's known version is
// before want; an unknown version carries anything.
func versionCarries(ctx context.Context, tx *sql.Tx, contact string, want byte) error {
	var version int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(peer_version, 0) FROM peer_contacts WHERE identity_key = ?`, contact).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if version > 0 && version < int(want) {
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
	return endTooOld(ctx, tx, s, messaging.CopySealVersion, `COALESCE(from_agent, '') = '' AND EXISTS (SELECT 1 FROM peer_message_rooms r
    WHERE r.contact = peer_messages.contact AND r.pairing_epoch = peer_messages.pairing_epoch AND r.direction = 'out' AND r.message_id = peer_messages.message_id)`)
}

// endTooOld refuses for good, as peer_too_old, the contact's queued
// messages that match, for a session at a version before want; a review
// request among them settles as refused, never left pending.
func endTooOld(ctx context.Context, tx *sql.Tx, s refsSession, want byte, match string) error {
	if s.version == 0 || s.version >= want {
		return nil
	}
	ids, err := queryStrings(ctx, tx, `UPDATE peer_messages SET state = 'refused', class = ?2, reason = ?3
WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND direction = 'out' AND state = 'queued' AND (`+match+`)
RETURNING message_id`, s.contact, messaging.Terminal, messaging.ReasonPeerTooOld, messaging.SystemSender)
	if err != nil {
		return err
	}
	return settleRefusedAsks(ctx, tx, askRefusal{s.contact, ids, messaging.ReasonPeerTooOld, s.now})
}

// askRefusal is a contact's messages refused for good, why and when.
type askRefusal struct {
	contact string
	ids     []string
	reason  string
	at      time.Time
}

// settleRefusedAsks settles the review requests among refused messages.
func settleRefusedAsks(ctx context.Context, tx *sql.Tx, r askRefusal) error {
	for _, id := range r.ids {
		if err := settleAsks(ctx, tx, askEnd{"refused", r.reason, r.at}, currentAsk(r.contact, id)); err != nil {
			return err
		}
	}
	return nil
}

// endUnbound ends, for a session at a version before review binding, the
// contact's queued review requests: refused for good, never sent without
// their request bound (#682).
func endUnbound(ctx context.Context, tx *sql.Tx, s refsSession) error {
	return endTooOld(ctx, tx, s, messaging.ReviewBindVersion, `review_ask IS NOT NULL`)
}

// reviewsCarried refuses, at queueing, a review request for a contact whose
// known version can't check its binding (#682).
func reviewsCarried(ctx context.Context, tx *sql.Tx, o outgoing) error {
	if o.m.Review == nil {
		return nil
	}
	return versionCarries(ctx, tx, o.key.contact, messaging.ReviewBindVersion)
}

// BindsReviews: this store binds review requests in their seals, so it
// speaks ReviewBindVersion.
func (p *PeerMessages) BindsReviews() bool { return true }

// unboundReview: a review request whose seal doesn't name it (#682), such
// as one queued before review binding.
func unboundReview(m messaging.Message) bool {
	if m.Review == nil {
		return false
	}
	seal, err := signing.ParseSeal(m.Seal)
	return err != nil || !slices.Contains(seal.Header.Recipients, protocol.ReviewRecipientPrefix+messaging.ReviewDigest(m.Review))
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
// and nothing goes out unsigned (#662). pairtask's own notices count as
// signed: they always are where a key is.
func sealsCarried(ctx context.Context, tx *sql.Tx, contact string, m messaging.Message) error {
	if len(m.Seal) == 0 && m.From != messaging.SystemSender {
		return nil
	}
	return versionCarries(ctx, tx, contact, messaging.SealVersion)
}

// endUnsealed ends, for a session at a version before seals, every queued
// signed message to the contact, and pairtask's own notices: refused for
// good, never sent with a seal stripped.
func endUnsealed(ctx context.Context, tx *sql.Tx, s refsSession) error {
	return endTooOld(ctx, tx, s, messaging.SealVersion, `COALESCE(from_agent, '') = ?4 OR EXISTS (SELECT 1 FROM peer_message_seals x
    WHERE x.contact = peer_messages.contact AND x.pairing_epoch = peer_messages.pairing_epoch AND x.direction = 'out' AND x.message_id = peer_messages.message_id)`)
}

// sealOrEnd, on a session's bound store, leaves no queued message unsigned
// (#662): pairtask's own notice queued before it was signed is signed now
// by the broker, as its agent; any other, such as one queued before this
// pairtask signed everything, is refused for good, visibly, never sent.
// No operator's message is ever signed after the fact.
func (p *PeerMessages) sealOrEnd(ctx context.Context, tx *sql.Tx, s refsSession) error {
	if p.fence == nil {
		return nil
	}
	rows, err := queryRows(ctx, tx, `WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND direction = 'out' AND state = 'queued'
    AND (review_ask IS NOT NULL OR NOT EXISTS (SELECT 1 FROM peer_message_seals x WHERE x.contact = peer_messages.contact
        AND x.pairing_epoch = peer_messages.pairing_epoch AND x.direction = 'out' AND x.message_id = peer_messages.message_id))`, s.contact)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := p.sealNow(ctx, tx, r); err != nil {
			return err
		}
	}
	return nil
}

// sealNow signs an unsigned notice, or ends an unsigned message or a
// review request its seal doesn't bind.
func (p *PeerMessages) sealNow(ctx context.Context, tx *sql.Tx, r storedRow) error {
	key := messageKey{r.Contact, messaging.DirOut, r.ID}
	rows := []messaging.Row{r.Row}
	if err := withKept(ctx, tx, rows); err != nil {
		return err
	}
	m := rows[0].Message
	reason, done, err := p.sealDecision(ctx, tx, key, m)
	if err != nil || done {
		return err
	}
	return endUnsignedRow(ctx, tx, refusedRow{key, reason, time.Now()})
}

// sealDecision is what becomes of a queued row: nothing, when it is signed
// and bound; signed now, for pairtask's own notice; else the reason it is
// refused for.
func (p *PeerMessages) sealDecision(ctx context.Context, tx *sql.Tx, key messageKey, m messaging.Message) (reason string, done bool, err error) {
	if len(m.Seal) > 0 {
		if !unboundReview(m) {
			return "", true, nil // signed, and bound where it is a review request
		}
		return messaging.ReasonInvalidSeal, false, nil // a review request queued before binding: never re-signed
	}
	if m.From != messaging.SystemSender || p.sealer == nil {
		return messaging.ReasonUnsigned, false, nil
	}
	if seal := p.sealer(key.contact, m); len(seal) > 0 {
		return "", true, keepSeal(ctx, tx, key, seal)
	}
	return messaging.ReasonUnsigned, false, nil
}

// refusedRow is one queued row refused for good, why and when.
type refusedRow struct {
	key    messageKey
	reason string
	at     time.Time
}

// endUnsignedRow refuses the row for good; a review request it is settles,
// and its file offers stop standing with it: nothing serves a file whose
// offer never went (#640).
func endUnsignedRow(ctx context.Context, tx *sql.Tx, r refusedRow) error {
	key := r.key
	if _, err := tx.ExecContext(ctx, `UPDATE peer_messages SET state = 'refused', class = ?4, reason = ?5
WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND direction = ?2 AND message_id = ?3 AND state = 'queued'`,
		key.contact, key.direction, key.id, messaging.Terminal, r.reason); err != nil {
		return err
	}
	if err := settleRefusedAsks(ctx, tx, askRefusal{key.contact, []string{key.id}, r.reason, r.at}); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE file_offers_out SET state = 'revoked', decided_at = ?3 WHERE contact = ?1 AND message_id = ?2 AND state = 'offered'`,
		key.contact, key.id, msgStamp(r.at))
	return err
}

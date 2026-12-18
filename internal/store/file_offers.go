package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// File offers on messages (#640). A message that offers files keeps its
// offers beside it, as it keeps its references. The sending side keeps
// each offer it made in file_offers_out, the grant a pull is checked
// against: this contact, this pairing, this offer, still standing. The
// receiving side keeps each offer it got in file_offers_in, with what it
// decided and how far it fetched.

const fileOffersSchema = `
CREATE TABLE IF NOT EXISTS peer_message_offers (
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    direction     TEXT NOT NULL,
    message_id    TEXT NOT NULL,
    offers        TEXT NOT NULL,
    PRIMARY KEY (contact, pairing_epoch, direction, message_id)
);
CREATE TABLE IF NOT EXISTS file_offers_out (
    offer_id      TEXT PRIMARY KEY,
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    message_id    TEXT NOT NULL,
    ref           INTEGER NOT NULL,
    from_agent    TEXT NOT NULL,
    to_agents     TEXT NOT NULL,
    label         TEXT NOT NULL,
    size          INTEGER NOT NULL,
    sha256        TEXT NOT NULL,
    exec          INTEGER NOT NULL,
    text          TEXT NOT NULL,
    state         TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    expires_at    TEXT NOT NULL,
    decided_at    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS file_offers_out_contact ON file_offers_out (contact, pairing_epoch, state);
CREATE TABLE IF NOT EXISTS file_offers_in (
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    offer_id      TEXT NOT NULL,
    message_id    TEXT NOT NULL,
    ref           INTEGER NOT NULL,
    to_agents     TEXT NOT NULL,
    label         TEXT NOT NULL,
    size          INTEGER NOT NULL,
    sha256        TEXT NOT NULL,
    exec_hint     INTEGER NOT NULL,
    exec          INTEGER NOT NULL DEFAULT 0,
    state         TEXT NOT NULL,
    reason        TEXT NOT NULL DEFAULT '',
    received      INTEGER NOT NULL DEFAULT 0,
    approved      INTEGER NOT NULL DEFAULT 0,
    released      TEXT NOT NULL DEFAULT '[]',
    saved_at      TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL,
    expires_at    TEXT NOT NULL,
    PRIMARY KEY (contact, offer_id)
);
CREATE INDEX IF NOT EXISTS file_offers_in_state ON file_offers_in (contact, pairing_epoch, state);
`

// Outbound offer states.
const (
	OfferPending = protocol.FilePending // an agent's file waiting for the operator
	OfferOffered = "offered"            // standing: the contact may pull it
	OfferDenied  = "denied"             // the operator said no; never sent
	OfferRevoked = "revoked"            // withdrawn after it was offered
	OfferExpired = "expired"
)

// Inbound offer states.
const (
	IncomingOffered  = "offered"             // received, not yet asked to fetch (never left in it)
	IncomingAwaiting = protocol.FileAwaiting // the operator decides before it is fetched
	IncomingFetching = "fetching"
	IncomingVerified = protocol.FileVerified // fetched and checked: kept in quarantine
	IncomingRejected = "rejected"            // the operator said no
	IncomingRefused  = "refused"             // the sender won't serve it
	IncomingFailed   = "failed"              // its bytes didn't match its reference
	IncomingExpired  = "expired"
)

// validOffers: a message's offers are within the rules.
func validOffers(m messaging.Message) bool {
	return len(m.Offers) == 0 || (m.Review == nil && messaging.ValidOffers(m))
}

// keepOffers stores a new message's offers beside it. An outbound offer
// must be one OfferFile made for this message; an inbound one becomes a
// file this side may fetch, as its settings say.
func keepOffers(ctx context.Context, tx *sql.Tx, key messageKey, m messaging.Message) error {
	if len(m.Offers) == 0 {
		return nil
	}
	data, err := json.Marshal(m.Offers)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO peer_message_offers (contact, pairing_epoch, direction, message_id, offers)
VALUES (?1, `+currentEpochOf1+`, ?2, ?3, ?4)`, key.contact, key.direction, key.id, string(data)); err != nil {
		return err
	}
	if key.direction == messaging.DirOut {
		return offersMade(ctx, tx, key, m)
	}
	return offersReceived(ctx, tx, key, m)
}

// offersMade: each outbound offer is a standing grant this side made for
// exactly this message, file and contact.
func offersMade(ctx context.Context, tx *sql.Tx, key messageKey, m messaging.Message) error {
	for _, o := range m.Offers {
		f := m.Files[o.Ref]
		var ok bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM file_offers_out WHERE offer_id = ?1 AND contact = ?2
    AND pairing_epoch = `+currentEpochAt(2)+` AND message_id = ?3 AND ref = ?4 AND size = ?5 AND sha256 = ?6 AND state = 'offered')`,
			o.ID, key.contact, key.id, o.Ref, f.Size, f.SHA256).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: an offer this side didn't make", messaging.ErrInvalid)
		}
	}
	return nil
}

// offersReceived keeps each inbound offer as a file this side may fetch:
// waiting for the operator, or fetching at once when the settings allow a
// file of its kind. An offer whose ID this contact already used is
// refused as a conflict.
func offersReceived(ctx context.Context, tx *sql.Tx, key messageKey, m messaging.Message) error {
	settings, err := fileSettings(ctx, tx)
	if err != nil {
		return err
	}
	to, err := json.Marshal(nonNil(m.To))
	if err != nil {
		return err
	}
	for _, o := range m.Offers {
		in := incomingOffer{key: key, offer: o, file: m.Files[o.Ref], to: string(to)}
		if in.state, in.reason, err = startState(ctx, tx, settings, in); err != nil {
			return err
		}
		if err := insertIncoming(ctx, tx, in); err != nil {
			return err
		}
	}
	return nil
}

// incomingOffer is one offer received on the message under key, with
// where it starts.
type incomingOffer struct {
	key           messageKey
	offer         messaging.Offer
	file          messaging.FileRef
	to            string
	state, reason string
}

// startState is firstState, held for the operator when fetching it would
// pass the quota.
func startState(ctx context.Context, tx *sql.Tx, s FileSettings, in incomingOffer) (string, string, error) {
	state := firstState(s, in.file.Path, in.offer.Exec)
	if state != IncomingFetching {
		return state, "", nil
	}
	err := roomFor(ctx, tx, in.key.contact, in.file.Size)
	if errors.Is(err, ErrFilesQuota) {
		return IncomingAwaiting, ReasonQuota, nil
	}
	return state, "", err
}

// insertIncoming keeps in; an offer ID this contact used already is a
// conflict.
func insertIncoming(ctx context.Context, tx *sql.Tx, in incomingOffer) error {
	o, f := in.offer, in.file
	res, err := tx.ExecContext(ctx, `INSERT INTO file_offers_in (contact, pairing_epoch, offer_id, message_id, ref, to_agents, label, size, sha256, exec_hint, state, reason, created_at, expires_at)
VALUES (?1, `+currentEpochOf1+`, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13) ON CONFLICT (contact, offer_id) DO NOTHING`,
		in.key.contact, o.ID, in.key.id, o.Ref, in.to, f.Path, f.Size, f.SHA256, o.Exec, in.state, in.reason, msgStamp(time.Now()), msgStamp(o.Expires))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, fmt.Errorf("%w: offer ID already used", messaging.ErrConflict))
	}
	return nil
}

// firstState is where an inbound offer starts: fetched at once when the
// settings accept a file of its kind as far as the receiver can tell yet
// (its label and the sender's hint), else waiting for the operator.
func firstState(s FileSettings, label string, execHint bool) string {
	switch s.Receive {
	case ReceiveFull:
		return IncomingFetching
	case ReceiveAuto:
		if !execHint && !execLabel(label) {
			return IncomingFetching
		}
	}
	return IncomingAwaiting
}

// sameOffers: the message kept under key offers exactly these, in this
// order; anything else is the same ID with other content.
func sameOffers(ctx context.Context, tx *sql.Tx, key messageKey, offers []messaging.Offer) error {
	held, err := offersOf(ctx, tx, key, 0)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(held, offers, sameOffer) {
		return fmt.Errorf("%w: the same message with other file offers", messaging.ErrConflict)
	}
	return nil
}

func sameOffer(a, b messaging.Offer) bool {
	return a.ID == b.ID && a.Ref == b.Ref && a.Exec == b.Exec && a.Expires.Equal(b.Expires)
}

// offersOf is a message's offers in its pairing; epoch 0 is the contact's
// current one.
func offersOf(ctx context.Context, q rowQuerier, key messageKey, epoch int64) ([]messaging.Offer, error) {
	contact, direction, id := key.contact, key.direction, key.id
	var data sql.NullString
	var err error
	if epoch == 0 {
		err = q.QueryRowContext(ctx, `SELECT offers FROM peer_message_offers
WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND direction = ?2 AND message_id = ?3`, contact, direction, id).Scan(&data)
	} else {
		err = q.QueryRowContext(ctx, `SELECT offers FROM peer_message_offers WHERE contact = ? AND pairing_epoch = ? AND direction = ? AND message_id = ?`,
			contact, epoch, direction, id).Scan(&data)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if !data.Valid {
		return nil, nil
	}
	var offers []messaging.Offer
	err = json.Unmarshal([]byte(data.String), &offers)
	return offers, err
}

// withOffers gives rows their offers, each from its own pairing.
func withOffers(ctx context.Context, q rowQuerier, rows []messaging.Row) error {
	for i := range rows {
		r := &rows[i]
		offers, err := offersOf(ctx, q, messageKey{r.Contact, r.Direction, r.ID}, epochOf(r.PairingEpoch))
		if err != nil {
			return err
		}
		r.Offers = offers
	}
	return nil
}

// pruneOffers drops the offers of messages no longer kept, as pruneFiles
// does their references. The grants and fetched files have their own
// expiry.
func pruneOffers(ctx context.Context, tx *sql.Tx, contact string, _ time.Time) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM peer_message_offers WHERE contact = ?1 AND NOT EXISTS (SELECT 1 FROM peer_messages m
    WHERE m.contact = peer_message_offers.contact AND COALESCE(NULLIF(m.pairing_epoch, 0), 1) = peer_message_offers.pairing_epoch
        AND m.direction = peer_message_offers.direction AND m.message_id = peer_message_offers.message_id)`, contact)
	return err
}

// KeepsOffers: this store keeps offers and serves pulls, so its sessions
// speak messaging.OfferVersion.
func (p *PeerMessages) KeepsOffers() bool { return true }

// ErrOffersUnsupported refuses a message with offers for a contact whose
// last session agreed a version that carries none.
var ErrOffersUnsupported = errors.New(messaging.ReasonOffersUnsupported + ": that contact's workspace needs a newer pairtask to receive files")

// offersCarried refuses a new message with offers for a contact whose
// last session, in its current pairing, agreed a version without them. A
// contact whose version isn't known yet is let through: Offer ends the
// message if it then turns out older.
func offersCarried(ctx context.Context, tx *sql.Tx, o outgoing) error {
	if len(o.m.Offers) == 0 {
		return nil
	}
	return offersCarriedTo(ctx, tx, o.key.contact)
}

// offersCarriedTo: the contact's version, when known, carries offers.
func offersCarriedTo(ctx context.Context, tx *sql.Tx, contact string) error {
	var version int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(peer_version, 0) FROM peer_contacts WHERE identity_key = ?`, contact).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if version > 0 && version < int(messaging.OfferVersion) {
		return ErrOffersUnsupported
	}
	return nil
}

// endUncarriedOffers ends, for a session at a version without offers, the
// contact's queued messages that carry any: refused for good on this
// side, never offered without them, and their offers stop standing.
func endUncarriedOffers(ctx context.Context, tx *sql.Tx, s refsSession) error {
	if s.version == 0 || s.version >= messaging.OfferVersion {
		return nil
	}
	ended, err := queryPairs(ctx, tx, `UPDATE peer_messages SET state = 'refused', class = ?2, reason = ?3
WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND direction = 'out' AND state = 'queued'
    AND EXISTS (SELECT 1 FROM peer_message_offers f WHERE f.contact = peer_messages.contact AND f.pairing_epoch = peer_messages.pairing_epoch
        AND f.direction = 'out' AND f.message_id = peer_messages.message_id)
RETURNING message_id, COALESCE(from_agent, '')`, s.contact, messaging.Terminal, messaging.ReasonOffersUnsupported)
	if err != nil {
		return err
	}
	for _, m := range ended {
		if _, err := tx.ExecContext(ctx, `UPDATE file_offers_out SET state = 'revoked', decided_at = ?3 WHERE contact = ?1 AND message_id = ?2 AND state = 'offered'`,
			s.contact, m[0], msgStamp(s.now)); err != nil {
			return err
		}
	}
	return nil
}

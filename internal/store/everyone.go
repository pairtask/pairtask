package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Messages to everyone (#663 step C, peer v20): one ⇄ message to the
// contact's operator and the agents it names together. Its row is the
// operator's (received, unread, read and acknowledged as any) and its
// agents get it through the import, as a message to them alone would.

// KeepsEveryone: this store keeps messages to everyone, so its sessions
// speak messaging.EveryoneVersion.
func (p *PeerMessages) KeepsEveryone() bool { return true }

// agentsAlone: a message for this side's agents and not its operator,
// which no human reads here.
func agentsAlone(m messaging.Message) bool { return forAgents(m) && !m.Operator }

// ErrEveryoneUnsupported: the contact's last session agreed a version
// without messages to its operator and agents together.
var ErrEveryoneUnsupported = errors.New("that workspace runs an older Pairtask that can't take one message to its operator and agents together; it needs to upgrade first")

// everyoneCarried refuses a new message to everyone for a contact whose
// last session, in its current pairing, agreed a version that carries
// none. One whose version isn't known yet is let through: Offer holds it
// if the version then turns out older.
func everyoneCarried(ctx context.Context, tx *sql.Tx, o outgoing) error {
	if !o.m.Operator {
		return nil
	}
	var version int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(peer_version, 0) FROM peer_contacts WHERE identity_key = ?`, o.key.contact).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if version != 0 && version < int(messaging.EveryoneVersion) {
		return ErrEveryoneUnsupported
	}
	return nil
}

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Presence with contacts (#497): what this node tells each contact it is,
// a Desktop or a broker, and which apps read its operator inbox now; and
// what each contact last said, kept per pairing so a re-pair starts with
// nothing (a reader from before can't reappear).

const peerPresenceSchema = `
CREATE TABLE IF NOT EXISTS peer_presence (
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    kind          INTEGER NOT NULL,
    readers       TEXT NOT NULL,
    at            TEXT NOT NULL,
    PRIMARY KEY (contact, pairing_epoch)
);
`

// ownPresence is this node's presence as the hub sets it; until it does,
// a node tells contacts nothing about itself (kind unknown, no readers).
type ownPresence struct {
	mu   sync.Mutex
	read func() messaging.Presence
	name func(context.Context) []byte // this machine's signed name record (#557); nil until the hub sets it
}

// SetOwnPresence sets what this node tells contacts it is, read at each
// session: its kind and the apps reading its inbox at that moment.
func (s *Store) SetOwnPresence(read func() messaging.Presence) {
	s.own.mu.Lock()
	defer s.own.mu.Unlock()
	s.own.read = read
}

// OwnPresence is what this node tells contact: the same for every contact,
// since a reader reads the inbox each of them may message.
func (p *PeerMessages) OwnPresence(context.Context, string) (messaging.Presence, error) {
	if p.own == nil {
		return messaging.Presence{}, nil
	}
	p.own.mu.Lock()
	read := p.own.read
	p.own.mu.Unlock()
	if read == nil {
		return messaging.Presence{}, nil
	}
	return read(), nil
}

// SetPeerPresence replaces what contact said it is, in its current
// pairing, saying whether it changed.
func (p *PeerMessages) SetPeerPresence(ctx context.Context, contact string, pr messaging.Presence, at time.Time) (bool, error) {
	readers := slices.Sorted(slices.Values(pr.Readers))
	data, err := json.Marshal(readers)
	if err != nil {
		return false, err
	}
	var changed bool
	err = p.inTx(ctx, contact, func(tx *sql.Tx) error {
		before, err := storedPresence(ctx, tx, contact)
		if err != nil {
			return err
		}
		changed = before.Kind != pr.Kind || !slices.Equal(before.Readers, readers)
		_, err = tx.ExecContext(ctx, `INSERT INTO peer_presence (contact, pairing_epoch, kind, readers, at) VALUES (?1, `+currentEpochOf1+`, ?2, ?3, ?4)
ON CONFLICT (contact, pairing_epoch) DO UPDATE SET kind = ?2, readers = ?3, at = ?4`, contact, int(pr.Kind), string(data), at.UTC().Format(time.RFC3339Nano))
		return err
	})
	return changed && err == nil, err
}

// PeerPresence is what contact last said it is in its current pairing, and
// when; zero when it never said (an older version, or a new pairing).
type PeerPresence struct {
	messaging.Presence
	At time.Time
}

// PeerPresence reads contact's presence.
func (p *PeerMessages) PeerPresence(ctx context.Context, contact string) (PeerPresence, error) {
	var out PeerPresence
	err := p.inTx(ctx, contact, func(tx *sql.Tx) (err error) {
		out, err = storedPresence(ctx, tx, contact)
		return err
	})
	return out, err
}

func storedPresence(ctx context.Context, tx *sql.Tx, contact string) (PeerPresence, error) {
	var kind int
	var readers, at string
	err := tx.QueryRowContext(ctx, `SELECT kind, readers, at FROM peer_presence WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1, contact).Scan(&kind, &readers, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return PeerPresence{}, nil
	}
	if err != nil {
		return PeerPresence{}, err
	}
	out := PeerPresence{Presence: messaging.Presence{Kind: byte(kind)}}
	if err := json.Unmarshal([]byte(readers), &out.Readers); err != nil {
		return PeerPresence{}, err
	}
	out.At, err = time.Parse(time.RFC3339Nano, at)
	return out, err
}

var _ messaging.PresenceStore = (*PeerMessages)(nil)

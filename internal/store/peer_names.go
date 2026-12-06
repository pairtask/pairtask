package store

import (
	"context"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/pairbook"
)

// Machine names with contacts (#557): each session gives the contact this
// machine's signed name record and keeps the contact's, when it verifies
// against the contact's own key and is newer than the one kept.

var _ messaging.NameStore = (*PeerMessages)(nil)

// SetOwnNameRecord sets where sessions read this machine's signed name
// record from: its wire bytes, or nil while it has none.
func (s *Store) SetOwnNameRecord(read func(context.Context) []byte) {
	s.own.mu.Lock()
	defer s.own.mu.Unlock()
	s.own.name = read
}

// OwnNameRecord is this machine's record for a session, or nil.
func (p *PeerMessages) OwnNameRecord(ctx context.Context) ([]byte, error) {
	if p.own == nil {
		return nil, nil
	}
	p.own.mu.Lock()
	read := p.own.name
	p.own.mu.Unlock()
	if read == nil {
		return nil, nil
	}
	return read(ctx), nil
}

// SetPeerNameRecord keeps contact's record. One that doesn't parse or
// verify, is older, or conflicts changes nothing and is no error: a bad
// name never fails a session.
func (p *PeerMessages) SetPeerNameRecord(ctx context.Context, contact string, record []byte, _ time.Time) (bool, error) {
	candidate, err := pairbook.ParseName(record)
	if err != nil || candidate.Verify(contact) != nil {
		return false, nil
	}
	names := &Store{db: p.db}
	before, err := names.MachineName(ctx, contact)
	if err != nil {
		return false, err
	}
	kept, verdict := names.KeepMachineName(ctx, contact, candidate)
	if verdict != nil && kept.IsZero() {
		return false, verdict // the store failed, not the record
	}
	return kept.Name != before.Name, nil
}

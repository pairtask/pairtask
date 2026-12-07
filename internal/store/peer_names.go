package store

import (
	"context"
	"errors"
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

// refusedName: a record the ordering or the checks turned down, as
// opposed to a store that failed to read or write.
func refusedName(err error) bool {
	return errors.Is(err, pairbook.ErrInvalid) || errors.Is(err, pairbook.ErrNameRollback) || errors.Is(err, pairbook.ErrNameConflict)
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
	kept, err := names.KeepMachineName(ctx, contact, candidate)
	if refusedName(err) {
		return false, nil // the record, not the store: the session goes on
	}
	if err != nil {
		return false, err
	}
	return kept.Name != before.Name, nil
}

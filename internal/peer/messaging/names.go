package messaging

import (
	"context"
	"time"
)

// Machine names (#557), version 14: before any message, each side gives
// the other its own name record, signed by its own key, or an empty one
// when its operator never named it. The receiver keeps the newest record
// that verifies against the contact's key and answers End; a record that
// doesn't verify changes nothing and never fails the session, so a bad
// name can't hold up messages.
//
// Identity moved to version 15 with it, as it moved for presence: no
// released store ever offered identity, and a store offers it only over
// names, so the versions stay one line.

const (
	// NameVersion is the first version that carries machine names.
	NameVersion byte = 14
	// FrameName is one side's signed name record; empty for none.
	FrameName byte = 38
	// MaxNameRecordBytes bounds a record: a 64-byte name, a key ID, a key
	// and a signature fit several times over.
	MaxNameRecordBytes = 1 << 10
)

// NameStore is what a NameVersion session needs besides Store.
type NameStore interface {
	// OwnNameRecord is this machine's signed name as its wire bytes, or
	// nil when it has none.
	OwnNameRecord(ctx context.Context) ([]byte, error)
	// SetPeerNameRecord keeps contact's record when it verifies against
	// contact's key and is newer, saying whether the name shown changed.
	// A record that doesn't verify is not an error.
	SetPeerNameRecord(ctx context.Context, contact string, record []byte, at time.Time) (bool, error)
}

var nameShape = shape{FrameName, 1}

// EncodeName is a record as a frame.
func EncodeName(record []byte) ([]byte, error) {
	if len(record) > MaxNameRecordBytes {
		return nil, ErrProtocol
	}
	return encode(FrameName, record)
}

// DecodeName reads a name frame's record; empty is no name.
func DecodeName(frame []byte) ([]byte, error) {
	f, err := decode(frame, nameShape)
	if err != nil {
		return nil, err
	}
	if len(f[0]) > MaxNameRecordBytes {
		return nil, ErrProtocol
	}
	return f[0], nil
}

func (s Session) names() (NameStore, bool) {
	if s.Version < NameVersion {
		return nil, false
	}
	ns, ok := s.Store.(NameStore)
	return ns, ok
}

// sendName gives the contact this machine's name record, answered by End.
func (s Session) sendName(ctx context.Context, _ *Result) error {
	ns, _ := s.names()
	record, err := ns.OwnNameRecord(ctx)
	if err != nil {
		return err
	}
	if err := s.send(EncodeName(record)); err != nil {
		return err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	return DecodeEnd(frame)
}

// receiveName keeps what the contact says its name is and answers; a
// changed name is progress, as a changed presence is.
func (s Session) receiveName(ctx context.Context, r *Result) error {
	ns, _ := s.names()
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	record, err := DecodeName(frame)
	if err != nil {
		return err
	}
	if len(record) > 0 {
		changed, err := ns.SetPeerNameRecord(ctx, s.Contact, record, s.Now())
		if err != nil {
			return err
		}
		r.NameChanged = r.NameChanged || changed
	}
	return s.send(EncodeEnd())
}

// nameSessionStore marks the name half's store errors too.
type nameSessionStore struct {
	presenceSessionStore
	ns NameStore
}

func (s nameSessionStore) OwnNameRecord(ctx context.Context) ([]byte, error) {
	record, err := s.ns.OwnNameRecord(ctx)
	return record, storeErr(err)
}

func (s nameSessionStore) SetPeerNameRecord(ctx context.Context, contact string, record []byte, at time.Time) (bool, error) {
	changed, err := s.ns.SetPeerNameRecord(ctx, contact, record, at)
	return changed, storeErr(err)
}

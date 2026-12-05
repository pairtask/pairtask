package messaging

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"time"
)

// Presence (#497), version 13: after the directory, each side tells the
// other what kind of node it is and which apps read its operator inbox
// now, its default readers. A reader reads the inbox every contact may
// already message, so no sharing step guards it. The receiver keeps the
// latest presence per contact, in that pairing, and answers End.
//
// Identity moved to version 14 with it: no released store ever offered
// version 13 (identity exchange was off in every release), and a store
// offers identity only over presence, so the versions stay one line.

const (
	// PresenceVersion is the first version that carries presence.
	PresenceVersion byte = 13
	// FramePresence is one side's kind and default readers.
	FramePresence byte = 37
)

// Node kinds as presence carries them.
const (
	KindUnknown byte = 0
	KindDesktop byte = 1 // a Mac running Pairtask Desktop
	KindBroker  byte = 2 // a sandbox or a Box
)

// Presence is a node's kind and the apps reading its operator inbox now.
type Presence struct {
	Kind    byte
	Readers []string
}

// PresenceStore is what a PresenceVersion session needs besides Store.
type PresenceStore interface {
	// OwnPresence is what this side tells contact.
	OwnPresence(ctx context.Context, contact string) (Presence, error)
	// SetPeerPresence replaces what contact said, saying whether it changed.
	SetPeerPresence(ctx context.Context, contact string, p Presence, at time.Time) (bool, error)
}

var presenceShape = shape{FramePresence, 2}

// EncodePresence is p as a frame: the kind byte and the readers, as a
// directory lists agents.
func EncodePresence(p Presence) ([]byte, error) {
	if p.Kind > KindBroker {
		return nil, fmt.Errorf("%w: presence kind %d", ErrProtocol, p.Kind)
	}
	readers, err := encodeReaders(p.Readers)
	if err != nil {
		return nil, err
	}
	return encode(FramePresence, []byte{p.Kind}, readers)
}

// DecodePresence reads a presence frame; an unknown kind reads as unknown,
// so a newer kind never fails a session.
func DecodePresence(frame []byte) (Presence, error) {
	f, err := decode(frame, presenceShape)
	if err != nil {
		return Presence{}, err
	}
	if len(f[0]) != 1 {
		return Presence{}, fmt.Errorf("%w: presence kind", ErrProtocol)
	}
	readers, err := decodeReaders(f[1])
	if err != nil {
		return Presence{}, err
	}
	kind := f[0][0]
	if kind > KindBroker {
		kind = KindUnknown
	}
	return Presence{Kind: kind, Readers: readers}, nil
}

// encodeReaders is a count byte and each name with a uint16 length; unlike
// a directory, an empty list is allowed.
func encodeReaders(names []string) ([]byte, error) {
	if len(names) > MaxAgents {
		return nil, fmt.Errorf("%w: more than %d readers", ErrProtocol, MaxAgents)
	}
	out := []byte{byte(len(names))}
	for _, n := range names {
		if n == "" || len(n) > math.MaxUint16 {
			return nil, fmt.Errorf("%w: reader name", ErrProtocol)
		}
		out = binary.BigEndian.AppendUint16(out, uint16(len(n)))
		out = append(out, n...)
	}
	return out, nil
}

func decodeReaders(b []byte) ([]string, error) {
	if len(b) == 0 || int(b[0]) > MaxAgents {
		return nil, fmt.Errorf("%w: readers", ErrProtocol)
	}
	n, rest := int(b[0]), b[1:]
	out := make([]string, 0, n)
	for range n {
		if len(rest) < 2 {
			return nil, fmt.Errorf("%w: readers", ErrProtocol)
		}
		size := int(binary.BigEndian.Uint16(rest))
		rest = rest[2:]
		if size == 0 || len(rest) < size {
			return nil, fmt.Errorf("%w: reader name", ErrProtocol)
		}
		out = append(out, string(rest[:size]))
		rest = rest[size:]
	}
	if len(rest) != 0 {
		return nil, fmt.Errorf("%w: readers trailing bytes", ErrProtocol)
	}
	return out, nil
}

func (s Session) presence() (PresenceStore, bool) {
	if s.Version < PresenceVersion {
		return nil, false
	}
	ps, ok := s.Store.(PresenceStore)
	return ps, ok
}

// sendPresence tells the contact this side's kind and readers, answered
// by End.
func (s Session) sendPresence(ctx context.Context, _ *Result) error {
	ps, _ := s.presence()
	p, err := ps.OwnPresence(ctx, s.Contact)
	if err != nil {
		return err
	}
	if err := s.send(EncodePresence(p)); err != nil {
		return err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	return DecodeEnd(frame)
}

// receivePresence keeps what the contact says and answers; a change is
// progress, as a directory's is (#296).
func (s Session) receivePresence(ctx context.Context, r *Result) error {
	ps, _ := s.presence()
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	p, err := DecodePresence(frame)
	if err != nil {
		return err
	}
	changed, err := ps.SetPeerPresence(ctx, s.Contact, p, s.Now())
	if err != nil {
		return err
	}
	r.PresenceChanged = r.PresenceChanged || changed
	return s.send(EncodeEnd())
}

// presenceSessionStore marks the presence half's store errors too.
type presenceSessionStore struct {
	claimSessionStore
	ps PresenceStore
}

func (s presenceSessionStore) OwnPresence(ctx context.Context, contact string) (Presence, error) {
	p, err := s.ps.OwnPresence(ctx, contact)
	return p, storeErr(err)
}

func (s presenceSessionStore) SetPeerPresence(ctx context.Context, contact string, p Presence, at time.Time) (bool, error) {
	changed, err := s.ps.SetPeerPresence(ctx, contact, p, at)
	return changed, storeErr(err)
}

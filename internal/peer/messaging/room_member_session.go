package messaging

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// RoomMemberStore is what a RoomMemberVersion session needs besides the
// leaves: the membership states this side owes the contact as a host,
// and those the contact sends as the host of its rooms (#663).
type RoomMemberStore interface {
	// KeepsRoomMembers is true for a store that does all of the below.
	KeepsRoomMembers() bool
	// PendingRoomMembers is up to max states still to send contact: the
	// latest of each room whose state it hasn't answered, reconciled
	// against the rooms here as they are now.
	PendingRoomMembers(ctx context.Context, contact string, max int) ([]RoomMember, error)
	// SettleRoomMember records the contact's answer to a state it was sent.
	SettleRoomMember(ctx context.Context, contact string, r RoomMemberReply) error
	// ReceiveRoomMember applies the contact's state for one of its rooms and
	// returns why it changed nothing, or "" when it is kept.
	ReceiveRoomMember(ctx context.Context, contact string, m RoomMember, at time.Time) (string, error)
}

// keepsRoomMembers: the store keeps people in rooms and membership states.
func keepsRoomMembers(st Store) bool {
	m, ok := st.(RoomMemberStore)
	return ok && m.KeepsRoomMembers() && keepsRoomPeople(st)
}

// roomMembers is the store's membership half, when the agreed version
// uses it.
func (s Session) roomMembers() (RoomMemberStore, bool) {
	if s.Version < RoomMemberVersion {
		return nil, false
	}
	m, ok := s.Store.(RoomMemberStore)
	return m, ok && m.KeepsRoomMembers()
}

// sendRoomMembers sends this side's pending states, each answered before
// the next; an answer settles its state either way.
func (s Session) sendRoomMembers(ctx context.Context, r *Result) error {
	ms, ok := s.roomMembers()
	if !ok {
		return nil
	}
	pending, err := ms.PendingRoomMembers(ctx, s.Contact, SessionMessages)
	if err != nil {
		return err
	}
	for _, m := range pending {
		if err := s.sendRoomMember(ctx, ms, m); err != nil {
			return err
		}
		r.RoomMembersSent++
	}
	return nil
}

func (s Session) sendRoomMember(ctx context.Context, ms RoomMemberStore, m RoomMember) error {
	if err := s.send(EncodeRoomMember(m)); err != nil {
		return err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	reply, err := DecodeRoomMemberReply(frame)
	if err != nil {
		return err
	}
	if reply != m.reply(reply.Reason) {
		return fmt.Errorf("%w: answer for another room membership", ErrProtocol)
	}
	return ms.SettleRoomMember(ctx, s.Contact, reply)
}

// answerRoomMember applies one state the peer sent and answers it.
func (s Session) answerRoomMember(ctx context.Context, frame []byte, r *Result) error {
	ms, ok := s.roomMembers()
	if !ok {
		return fmt.Errorf("%w: a room membership before version %d", ErrProtocol, RoomMemberVersion)
	}
	m, err := DecodeRoomMember(frame)
	if err != nil {
		return err
	}
	reason, err := ms.ReceiveRoomMember(ctx, s.Contact, m, s.Now())
	if err != nil {
		return err
	}
	if reason == "" {
		r.RoomMembersKept++
	}
	return s.send(EncodeRoomMemberReply(m.reply(reason)))
}

// memberHalf marks the membership half's store errors.
type memberHalf struct{ ms RoomMemberStore }

func (h memberHalf) KeepsRoomMembers() bool { return h.ms != nil && h.ms.KeepsRoomMembers() }

func (h memberHalf) PendingRoomMembers(ctx context.Context, contact string, max int) ([]RoomMember, error) {
	out, err := h.ms.PendingRoomMembers(ctx, contact, max)
	return slices.Clip(out), storeErr(err)
}

func (h memberHalf) SettleRoomMember(ctx context.Context, contact string, r RoomMemberReply) error {
	return storeErr(h.ms.SettleRoomMember(ctx, contact, r))
}

func (h memberHalf) ReceiveRoomMember(ctx context.Context, contact string, m RoomMember, at time.Time) (string, error) {
	reason, err := h.ms.ReceiveRoomMember(ctx, contact, m, at)
	return reason, storeErr(err)
}

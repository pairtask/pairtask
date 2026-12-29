package messaging

import (
	"context"
	"fmt"
	"time"
)

// RoomJoinStore is what a RoomJoinVersion session needs besides Store:
// the join notices this side owes the contact, as the member asking or as
// the host answering, and those the contact sends (#628).
type RoomJoinStore interface {
	Store
	// KeepsRoomJoins is true for a store that does all of the below.
	KeepsRoomJoins() bool
	// PendingRoomJoins is up to max notices still to send contact, oldest
	// first.
	PendingRoomJoins(ctx context.Context, contact string, max int) ([]RoomJoin, error)
	// SettleRoomJoin records the contact's answer to the notice it was
	// sent: kept there, or dropped for good.
	SettleRoomJoin(ctx context.Context, contact string, r RoomJoinReply) error
	// ReceiveRoomJoin takes the contact's notice and returns why it is
	// dropped for good, or "" when it is kept.
	ReceiveRoomJoin(ctx context.Context, contact string, n RoomJoin, at time.Time) (string, error)
}

// keepsRoomJoins: the store keeps rooms and join notices for them.
func keepsRoomJoins(st Store) bool {
	j, ok := st.(RoomJoinStore)
	return ok && j.KeepsRoomJoins() && keepsRooms(st)
}

// roomJoins is the store's join half, when the agreed version uses it.
func (s Session) roomJoins() (RoomJoinStore, bool) {
	if s.Version < RoomJoinVersion {
		return nil, false
	}
	j, ok := s.Store.(RoomJoinStore)
	return j, ok && j.KeepsRoomJoins()
}

// sendRoomJoins sends this side's pending join notices, each answered
// before the next. An answer settles its notice either way: a dropped one
// is never offered again.
func (s Session) sendRoomJoins(ctx context.Context, r *Result) error {
	js, _ := s.roomJoins()
	pending, err := js.PendingRoomJoins(ctx, s.Contact, SessionMessages)
	if err != nil {
		return err
	}
	for _, n := range pending {
		if err := s.sendRoomJoin(ctx, js, n); err != nil {
			return err
		}
		r.RoomJoinsSent++
	}
	if err := s.sendRoomLeaves(ctx, r); err != nil {
		return err
	}
	if err := s.sendRoomMembers(ctx, r); err != nil {
		return err
	}
	if err := s.sendRoomClaims(ctx, r); err != nil {
		return err
	}
	return s.send(EncodeEnd())
}

func (s Session) sendRoomJoin(ctx context.Context, js RoomJoinStore, n RoomJoin) error {
	if err := s.send(EncodeRoomJoin(n)); err != nil {
		return err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	reply, err := DecodeRoomJoinReply(frame)
	if err != nil {
		return err
	}
	if reply != n.reply(reply.Reason) {
		return fmt.Errorf("%w: answer for another room join", ErrProtocol)
	}
	return js.SettleRoomJoin(ctx, s.Contact, reply)
}

// receiveRoomJoins takes the peer's join notices, answering each, until
// its End.
func (s Session) receiveRoomJoins(ctx context.Context, r *Result) error {
	for count := 0; ; count++ {
		frame, err := s.Frames.Recv()
		if err != nil {
			return err
		}
		kind, _ := Kind(frame)
		if kind == FrameEnd {
			return DecodeEnd(frame)
		}
		if count >= 4*SessionMessages {
			return fmt.Errorf("%w: more room joins, leaves and memberships than a session carries", ErrProtocol)
		}
		if err := s.answerJoinPhase(ctx, kind, frame, r); err != nil {
			return err
		}
	}
}

// answerJoinPhase answers one frame of the join phase: a join notice,
// from RoomLeaveVersion a leave, from RoomMemberVersion a membership, from
// RoomClaimsVersion the claims on a message.
func (s Session) answerJoinPhase(ctx context.Context, kind byte, frame []byte, r *Result) error {
	switch kind {
	case FrameRoomLeave:
		return s.answerRoomLeave(ctx, frame, r)
	case FrameRoomMember:
		return s.answerRoomMember(ctx, frame, r)
	case FrameRoomClaims:
		return s.answerRoomClaims(ctx, frame, r)
	}
	js, _ := s.roomJoins()
	return s.answerRoomJoin(ctx, js, frame, r)
}

func (s Session) answerRoomJoin(ctx context.Context, js RoomJoinStore, frame []byte, r *Result) error {
	n, err := DecodeRoomJoin(frame)
	if err != nil {
		return err
	}
	reason, err := js.ReceiveRoomJoin(ctx, s.Contact, n, s.Now())
	if err != nil {
		return err
	}
	if reason == "" {
		r.RoomJoinsStored++
	} else {
		r.RoomJoinsDropped++
	}
	return s.send(EncodeRoomJoinReply(n.reply(reason)))
}

// joinHalf marks the join half's store errors.
type joinHalf struct{ js RoomJoinStore }

func (h joinHalf) KeepsRoomJoins() bool { return h.js.KeepsRoomJoins() }

func (h joinHalf) PendingRoomJoins(ctx context.Context, contact string, max int) ([]RoomJoin, error) {
	out, err := h.js.PendingRoomJoins(ctx, contact, max)
	return out, storeErr(err)
}

func (h joinHalf) SettleRoomJoin(ctx context.Context, contact string, r RoomJoinReply) error {
	return storeErr(h.js.SettleRoomJoin(ctx, contact, r))
}

func (h joinHalf) ReceiveRoomJoin(ctx context.Context, contact string, n RoomJoin, at time.Time) (string, error) {
	reason, err := h.js.ReceiveRoomJoin(ctx, contact, n, at)
	return reason, storeErr(err)
}

// A session's store that keeps join notices, without and with identity.
type (
	joinSessionStore struct {
		nameSessionStore
		joinHalf
		leaveHalf
		memberHalf
		claimStateHalf
		offerHalf
	}
	identityJoinSessionStore struct {
		identitySessionStore
		joinHalf
		leaveHalf
		memberHalf
		claimStateHalf
		offerHalf
	}
)

// wrapNamed adds the join and identity halves a store that keeps names
// may have.
func wrapNamed(st Store, named nameSessionStore) Store {
	js, _ := st.(RoomJoinStore)
	joins := keepsRoomJoins(st)
	leaves := leaveHalf{}
	if keepsRoomLeaves(st) {
		leaves.ls = st.(RoomLeaveStore)
	}
	members := memberHalf{}
	if keepsRoomMembers(st) {
		members.ms = st.(RoomMemberStore)
	}
	claims := claimStateHalf{}
	if keepsRoomClaims(st) {
		claims.rcs = st.(RoomClaimsStore)
	}
	offers := offerHalf{}
	if keepsOffers(st) {
		offers.os = st.(OfferStore)
	}
	is, ok := st.(IdentityStore)
	switch {
	case ok && joins:
		return identityJoinSessionStore{identitySessionStore{named, is}, joinHalf{js}, leaves, members, claims, offers}
	case ok:
		return identitySessionStore{named, is}
	case joins:
		return joinSessionStore{named, joinHalf{js}, leaves, members, claims, offers}
	}
	return named
}

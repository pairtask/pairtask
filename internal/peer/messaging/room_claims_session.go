package messaging

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// RoomClaimsStore is what a RoomClaimsVersion session needs besides the
// memberships: the claim states this side owes the contact as a host, and
// those the contact sends as the host of its rooms.
type RoomClaimsStore interface {
	// KeepsRoomClaims is true for a store that does all of the below.
	KeepsRoomClaims() bool
	// PendingRoomClaims is up to max states still to send contact, each the
	// latest of its message.
	PendingRoomClaims(ctx context.Context, contact string, max int) ([]RoomClaims, error)
	// SettleRoomClaims records the contact's answer to a state it was sent.
	SettleRoomClaims(ctx context.Context, contact string, r RoomClaimsReply) error
	// ReceiveRoomClaims applies the contact's state for a message in one of
	// its rooms and returns why it changed nothing, or "" when it is kept.
	ReceiveRoomClaims(ctx context.Context, contact string, c RoomClaims, at time.Time) (string, error)
}

// keepsRoomClaims: the store keeps memberships and claim states.
func keepsRoomClaims(st Store) bool {
	c, ok := st.(RoomClaimsStore)
	return ok && c.KeepsRoomClaims() && keepsRoomMembers(st)
}

// roomClaims is the store's claim state half, when the agreed version uses
// it.
func (s Session) roomClaims() (RoomClaimsStore, bool) {
	if s.Version < RoomClaimsVersion {
		return nil, false
	}
	c, ok := s.Store.(RoomClaimsStore)
	return c, ok && c.KeepsRoomClaims()
}

// sendRoomClaims sends this side's pending states, each answered before
// the next; an answer settles its state either way.
func (s Session) sendRoomClaims(ctx context.Context, r *Result) error {
	cs, ok := s.roomClaims()
	if !ok {
		return nil
	}
	pending, err := cs.PendingRoomClaims(ctx, s.Contact, SessionMessages)
	if err != nil {
		return err
	}
	for _, c := range pending {
		if err := s.sendRoomClaimState(ctx, cs, c); err != nil {
			return err
		}
		r.RoomClaimsSent++
	}
	return nil
}

func (s Session) sendRoomClaimState(ctx context.Context, cs RoomClaimsStore, c RoomClaims) error {
	if err := s.send(EncodeRoomClaims(c)); err != nil {
		return err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	reply, err := DecodeRoomClaimsReply(frame)
	if err != nil {
		return err
	}
	if reply != c.reply(reply.Reason) {
		return fmt.Errorf("%w: answer for another room claims", ErrProtocol)
	}
	return cs.SettleRoomClaims(ctx, s.Contact, reply)
}

// answerRoomClaims applies one state the peer sent and answers it.
func (s Session) answerRoomClaims(ctx context.Context, frame []byte, r *Result) error {
	cs, ok := s.roomClaims()
	if !ok {
		return fmt.Errorf("%w: room claims before version %d", ErrProtocol, RoomClaimsVersion)
	}
	c, err := DecodeRoomClaims(frame)
	if err != nil {
		return err
	}
	reason, err := cs.ReceiveRoomClaims(ctx, s.Contact, c, s.Now())
	if err != nil {
		return err
	}
	if reason == "" {
		r.RoomClaimsKept++
	}
	return s.send(EncodeRoomClaimsReply(c.reply(reason)))
}

// claimStateHalf marks the claim state half's store errors.
type claimStateHalf struct{ rcs RoomClaimsStore }

func (h claimStateHalf) KeepsRoomClaims() bool { return h.rcs != nil && h.rcs.KeepsRoomClaims() }

func (h claimStateHalf) PendingRoomClaims(ctx context.Context, contact string, max int) ([]RoomClaims, error) {
	out, err := h.rcs.PendingRoomClaims(ctx, contact, max)
	return slices.Clip(out), storeErr(err)
}

func (h claimStateHalf) SettleRoomClaims(ctx context.Context, contact string, r RoomClaimsReply) error {
	return storeErr(h.rcs.SettleRoomClaims(ctx, contact, r))
}

func (h claimStateHalf) ReceiveRoomClaims(ctx context.Context, contact string, c RoomClaims, at time.Time) (string, error) {
	reason, err := h.rcs.ReceiveRoomClaims(ctx, contact, c, at)
	return reason, storeErr(err)
}

// claimHalfOf is the store's claim state half, empty when it keeps none.
func claimHalfOf(st Store) claimStateHalf {
	if !keepsRoomClaims(st) {
		return claimStateHalf{}
	}
	return claimStateHalf{st.(RoomClaimsStore)}
}

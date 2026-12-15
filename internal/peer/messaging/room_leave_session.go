package messaging

import (
	"context"
	"fmt"
	"time"
)

// RoomLeaveStore is what a RoomLeaveVersion session needs besides the
// join notices: the leaves this side owes the contact, and those the
// contact sends (#643).
type RoomLeaveStore interface {
	// KeepsRoomLeaves is true for a store that does all of the below.
	KeepsRoomLeaves() bool
	// PendingRoomLeaves is up to max leaves still to send contact, oldest
	// first.
	PendingRoomLeaves(ctx context.Context, contact string, max int) ([]RoomLeave, error)
	// SettleRoomLeave records the contact's answer to the leave it was sent.
	SettleRoomLeave(ctx context.Context, contact string, r RoomLeaveReply) error
	// ReceiveRoomLeave applies the contact's leave and returns why it
	// changed nothing, or "" when the agent left.
	ReceiveRoomLeave(ctx context.Context, contact string, n RoomLeave, at time.Time) (string, error)
}

// keepsRoomLeaves: the store keeps join notices and leaves.
func keepsRoomLeaves(st Store) bool {
	l, ok := st.(RoomLeaveStore)
	return ok && l.KeepsRoomLeaves() && keepsRoomJoins(st)
}

// roomLeaves is the store's leave half, when the agreed version uses it.
func (s Session) roomLeaves() (RoomLeaveStore, bool) {
	if s.Version < RoomLeaveVersion {
		return nil, false
	}
	l, ok := s.Store.(RoomLeaveStore)
	return l, ok && l.KeepsRoomLeaves()
}

// sendRoomLeaves sends this side's pending leaves, each answered before
// the next; an answer settles its leave either way.
func (s Session) sendRoomLeaves(ctx context.Context, r *Result) error {
	ls, ok := s.roomLeaves()
	if !ok {
		return nil
	}
	pending, err := ls.PendingRoomLeaves(ctx, s.Contact, SessionMessages)
	if err != nil {
		return err
	}
	for _, n := range pending {
		if n.Person != 0 && s.Version < RoomPersonVersion {
			continue // a person's leave waits for a session that carries it
		}
		if err := s.sendRoomLeave(ctx, ls, n); err != nil {
			return err
		}
		r.RoomLeavesSent++
	}
	return nil
}

func (s Session) sendRoomLeave(ctx context.Context, ls RoomLeaveStore, n RoomLeave) error {
	if err := s.send(EncodeRoomLeave(n)); err != nil {
		return err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	reply, err := DecodeRoomLeaveReply(frame)
	if err != nil {
		return err
	}
	if reply != n.reply(reply.Reason) {
		return fmt.Errorf("%w: answer for another room leave", ErrProtocol)
	}
	return ls.SettleRoomLeave(ctx, s.Contact, reply)
}

// answerRoomLeave applies one leave the peer sent and answers it.
func (s Session) answerRoomLeave(ctx context.Context, frame []byte, r *Result) error {
	ls, ok := s.roomLeaves()
	if !ok {
		return fmt.Errorf("%w: a room leave before version %d", ErrProtocol, RoomLeaveVersion)
	}
	n, err := DecodeRoomLeave(frame)
	if err != nil {
		return err
	}
	if n.Person != 0 && s.Version < RoomPersonVersion {
		return fmt.Errorf("%w: a person's room leave before version %d", ErrProtocol, RoomPersonVersion)
	}
	reason, err := ls.ReceiveRoomLeave(ctx, s.Contact, n, s.Now())
	if err != nil {
		return err
	}
	if reason == "" {
		r.RoomLeavesApplied++
	}
	return s.send(EncodeRoomLeaveReply(n.reply(reason)))
}

// leaveHalf marks the leave half's store errors.
type leaveHalf struct{ ls RoomLeaveStore }

func (h leaveHalf) KeepsRoomLeaves() bool { return h.ls != nil && h.ls.KeepsRoomLeaves() }

func (h leaveHalf) PendingRoomLeaves(ctx context.Context, contact string, max int) ([]RoomLeave, error) {
	out, err := h.ls.PendingRoomLeaves(ctx, contact, max)
	return out, storeErr(err)
}

func (h leaveHalf) SettleRoomLeave(ctx context.Context, contact string, r RoomLeaveReply) error {
	return storeErr(h.ls.SettleRoomLeave(ctx, contact, r))
}

func (h leaveHalf) ReceiveRoomLeave(ctx context.Context, contact string, n RoomLeave, at time.Time) (string, error) {
	reason, err := h.ls.ReceiveRoomLeave(ctx, contact, n, at)
	return reason, storeErr(err)
}

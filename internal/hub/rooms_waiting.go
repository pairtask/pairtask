package hub

import (
	"context"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// roomsWaiting answers which rooms wait for this workspace's person; seen
// first notes that they saw one they were added to. Neither changes a room
// or a membership, and the app asks often, so neither is audited.
func (h *Hub) roomsWaiting(ctx context.Context, msg protocol.Message) protocol.Message {
	if err := protocol.ValidateRoomsWaiting(msg); err != nil {
		return (&routingError{protocol.ErrMalformedFrame, err.Error()}).frame(msg.MessageID)
	}
	if msg.RoomOp == protocol.RoomOpSeen {
		if err := h.store.SeeRoom(ctx, store.RoomSeen{Contact: msg.ContactKey, Room: msg.Room, Through: msg.Seq, Gen: msg.RoomGen, Pairing: msg.ContactEpoch}); err != nil {
			return (&routingError{protocol.ErrInternal, "not stored"}).frame(msg.MessageID)
		}
		h.emit(protocol.SessionEvent{Kind: protocol.EventRoomsChanged})
	}
	list, err := h.store.RoomsWaiting(ctx)
	if err != nil {
		h.log.Error("rooms waiting unreadable", "error", err)
		return (&routingError{protocol.ErrInternal, "rooms unavailable"}).frame(msg.MessageID)
	}
	out := protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: msg.MessageID, RoomsWaiting: &list}
	for len(list.Rooms) > 0 && encodedLen(out)+snapshotReserve > protocol.MaxFrameBytes {
		list.Rooms, list.Truncated = list.Rooms[:len(list.Rooms)-1], true
	}
	return out
}

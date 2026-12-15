package hub

import (
	"context"
	"errors"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// hostedRooms reads only this operator's memberships at the named host.
// No rooms-changed event is emitted for a read.
func (h *Hub) hostedRooms(ctx context.Context, msg protocol.Message, auditID int64) protocol.Message {
	list, rerr := h.readHostedRooms(ctx, msg)
	if rerr != nil {
		h.finishAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditRejected, Detail: rerr.code})
		return rerr.frame(msg.MessageID)
	}
	h.finishAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditAccepted})
	return protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: msg.MessageID, HostedRooms: &list}
}

func (h *Hub) readHostedRooms(ctx context.Context, msg protocol.Message) (protocol.HostedRoomList, *routingError) {
	if err := protocol.ValidateHostedRooms(msg); err != nil {
		return protocol.HostedRoomList{}, &routingError{protocol.ErrMalformedFrame, err.Error()}
	}
	list, err := h.store.HostedRooms(ctx, msg.ContactKey)
	if err == nil {
		return list, nil
	}
	var rerr *routingError
	if !errors.As(remoteRoomRefusal(err), &rerr) {
		rerr = &routingError{protocol.ErrInternal, "hosted rooms unavailable"}
	}
	return protocol.HostedRoomList{}, rerr
}

package hub

import (
	"context"
	"errors"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// hostedRooms reads this operator's and local agents' memberships at the named host.
// No rooms-changed event is emitted for a read.
func (h *Hub) hostedRooms(ctx context.Context, msg protocol.Message, auditID int64) protocol.Message {
	list, rerr := h.readHostedRooms(ctx, msg)
	if rerr != nil {
		h.finishAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditRejected, Detail: rerr.code})
		return rerr.frame(msg.MessageID)
	}
	h.finishAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditAccepted})
	return hostedResult(msg.MessageID, list)
}

// Even a single host can have many long agent names that expand when
// escaped for JSON. Never drop a personal generation to fit agent names.
func hostedResult(id string, list protocol.HostedRoomList) protocol.Message {
	lists := []protocol.HostedRoomList{list}
	out := protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: id, HostedRooms: &lists[0]}
	for trimAgentRooms(lists, encodedLen(out)+snapshotReserve-protocol.MaxFrameBytes) {
	}
	return out
}

// Remove whole rows from the longest lists first. Keep each total, and
// tell the client which lists were cut. The caller rechecks the encoded
// size to account for the truncation flags.
func trimAgentRooms(lists []protocol.HostedRoomList, excess int) bool {
	trimmed := false
	for pos := protocol.ListedRooms - 1; pos >= 0 && excess > 0; pos-- {
		for i := range lists {
			list := &lists[i]
			if len(list.AgentRooms) <= pos {
				continue
			}
			excess -= encodedLen(list.AgentRooms[pos])
			list.AgentRooms = list.AgentRooms[:pos]
			list.AgentRoomsTruncated = true
			trimmed = true
			if excess <= 0 {
				break
			}
		}
	}
	return trimmed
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

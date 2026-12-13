package hub

import (
	"context"

	"github.com/pairtask/pairtask/internal/protocol"
)

func (h *Hub) pairedRequestStatus(ctx context.Context, in Inbound) protocol.Message {
	m := in.Msg
	if !validStatusRequest(in) {
		return statusError(m.RequestID, protocol.ErrMalformedFrame, "request_status needs protocol version 34 and a request_id and message_id of 1–128 bytes")
	}
	v, err := h.store.PairedRequestStatus(ctx, in.From.ID, m.MessageID)
	if err != nil {
		return statusError(m.RequestID, protocol.ErrInternal, "paired request status unavailable")
	}
	h.setQueuedRequestLink(v)
	return protocol.Message{Type: protocol.TypeRequestStatusResult, RequestID: m.RequestID, RequestStatus: v}
}

func validStatusRequest(in Inbound) bool {
	if in.From.ProtocolVersion < protocol.RequestStatusVersion {
		return false
	}
	return validRequestStatusID(in.Msg.RequestID) && validRequestStatusID(in.Msg.MessageID)
}

func validRequestStatusID(id string) bool {
	return len(id) > 0 && len(id) <= 128
}

func (h *Hub) setQueuedRequestLink(v *protocol.PairedRequestStatus) {
	if v == nil {
		return
	}
	if v.Link != "" || v.Delivery != "queued" {
		return
	}
	sync := h.MessageSyncStatus(v.Workspace)
	switch {
	case sync.Live:
		v.Link = "connected"
	case !sync.FailingSince.IsZero():
		v.Link = "failing"
		v.FailingSince = optionalTime(sync.FailingSince)
	default:
		v.Link = "unconfirmed"
	}
}

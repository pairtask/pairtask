package hub

import (
	"cmp"
	"context"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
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
	if v != nil {
		v.Summary = v.Summarize(h.waitingWhy(ctx, v))
	}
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

// waitingWhy is why a queued message to its workspace may not have left, ""
// when nothing is known or it isn't waiting. It names only what was seen: a
// pause, a full inbox, failing sessions, or when the last session was. An
// open link explains no wait, and who opens the connection isn't known
// before the first attempt, so neither is offered as a reason.
func (h *Hub) waitingWhy(ctx context.Context, v *protocol.PairedRequestStatus) string {
	if v.Delivery != "queued" {
		return ""
	}
	if v.Link == "paused" {
		return "the link is paused"
	}
	sync := h.contactSyncView(v.Workspace)
	return queuedWhy(protocol.PairingContactSummary{Sync: sync, Held: h.heldFor(ctx, v.Workspace)})
}

func queuedWhy(s protocol.PairingContactSummary) string {
	switch {
	case s.Held != nil:
		return protocol.WaitingReason(protocol.PairingContactView{Summary: &s})
	case s.Sync.Live:
		return ""
	case s.Sync.LastFailure != "":
		return protocol.WaitingReason(protocol.PairingContactView{Summary: &s})
	case s.Sync.LastSuccess != nil:
		return "the last session with it was at " + s.Sync.LastSuccess.UTC().Format("2 Jan 15:04 UTC")
	}
	return ""
}

// keepRefusal keeps why an agent's send to a paired workspace was refused,
// so request_status can say it under the message's own ID. contact is ""
// when the workspace couldn't be told; then it is as the agent named it.
func (h *Hub) keepRefusal(ctx context.Context, in Inbound, contact string, rerr *routingError) {
	if in.Msg.MessageID == "" {
		return
	}
	err := h.store.KeepSendRefusal(ctx, store.SendRefusal{Agent: in.From.ID, MessageID: in.Msg.MessageID, Workspace: cmp.Or(contact, in.Msg.Workspace), Code: rerr.code, Reason: rerr.detail, At: time.Now()})
	if err != nil {
		h.log.Warn("refusal of a send not kept", "message_id", in.Msg.MessageID, "err", err)
	}
}

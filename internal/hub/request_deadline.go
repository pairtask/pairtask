package hub

import (
	"context"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func checkDeadline(msg protocol.Message, version int) *routingError {
	if msg.ExpectedBy == nil {
		return nil
	}
	if version < protocol.RequestDeadlineVersion {
		return &routingError{protocol.ErrMalformedFrame, "expected_by requires protocol version 35"}
	}
	if !msg.Durable || msg.Workspace == "" {
		return &routingError{protocol.ErrMalformedFrame, "expected_by requires a durable paired request"}
	}
	return nil
}

func (h *Hub) notifyRequestDeadlines(ctx context.Context, clients map[string]*Client, now time.Time) {
	if h.store == nil {
		return
	}
	due, err := h.store.DueRequestDeadlines(ctx, now)
	if err != nil {
		h.log.Error("read paired request deadlines", "err", err)
		return
	}
	if len(due) == 0 {
		return
	}
	sessions := make(map[string]string, len(clients))
	for agent, c := range clients {
		sessions[agent] = c.SessionID
	}
	for _, cursor := range due {
		notices, err := h.store.NotifyRequestDeadline(ctx, cursor, store.DeadlineDelivery{Seq: h.seq + 1, Sessions: sessions, Sealer: h.peerSealer(ctx), Now: now})
		if err != nil {
			h.log.Error("paired request reminder", "cursor", cursor, "err", err)
			continue
		}
		if notices.Local != nil {
			h.seq++
			if c := clients[notices.Local.To]; c != nil {
				h.enqueue(clients, c, *notices.Local)
			}
		}
		if notices.Contact != "" {
			h.SyncMessages(notices.Contact)
		}
	}
}

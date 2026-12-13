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
	if remoteWithoutTo(msg) {
		return &routingError{protocol.ErrMalformedFrame, "expected_by goes with a request to one agent or the operator there, not a room post or an answer without to"}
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
		h.deliverDeadlineNotices(clients, notices)
	}
}

func (h *Hub) deliverDeadlineNotices(clients map[string]*Client, notices store.DeadlineNotices) {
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

func (h *Hub) startDeadlineTimer(ctx context.Context) {
	h.deadlineTimer = time.AfterFunc(time.Hour, func() {
		h.deadlineDue.Store(true)
		select {
		case h.pair.changed <- struct{}{}:
		default:
		}
	})
	h.deadlineTimer.Stop()
	h.armRequestDeadline(ctx)
}

func (h *Hub) processDueDeadlines(ctx context.Context, clients map[string]*Client) {
	if !h.deadlineDue.Swap(false) {
		return
	}
	h.notifyRequestDeadlines(ctx, clients, time.Now().UTC())
	h.armRequestDeadline(ctx)
}

// armRequestDeadline sleeps until the earliest durable reminder, including
// after a restart. An empty deadline table leaves the timer stopped.
func (h *Hub) armRequestDeadline(ctx context.Context) {
	if h.store == nil || h.deadlineTimer == nil {
		return
	}
	next, err := h.store.NextRequestDeadline(ctx)
	if err != nil {
		h.log.Error("schedule paired request reminder", "err", err)
		h.deadlineTimer.Reset(time.Second)
		return
	}
	if next == nil {
		h.deadlineTimer.Stop()
		return
	}
	h.deadlineTimer.Reset(max(100*time.Millisecond, time.Until(*next)))
}

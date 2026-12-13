package hub

import (
	"context"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Room copies (#622) are staged by the store in the post's own
// transaction; the hub drains them into their outboxes, on its own
// goroutine, which alone holds the broker key that signs an agent's copy:
// after each room post, when a drain is due, and at start.

// drainRoomCopies queues what is staged and wakes each workspace that got
// a copy; a copy dropped for good is logged with why.
func (h *Hub) drainRoomCopies(ctx context.Context) {
	if h.store == nil {
		return
	}
	drain, err := h.store.DrainRoomCopies(ctx, h.peerSealer(ctx), time.Now())
	for _, d := range drain.Dropped {
		h.log.Info("room copy dropped", "contact", d.Contact, "message_id", d.MessageID, "reason", d.Reason)
	}
	if err != nil {
		h.log.Info("room copies wait", "err", err)
	}
	for _, contact := range drain.Queued {
		h.SyncMessages(contact)
	}
}

// roomPosted drains the copies a post to a room just staged (#622).
func (h *Hub) roomPosted(ctx context.Context, msg protocol.Message) {
	if msg.Room != "" {
		h.drainRoomCopies(ctx)
	}
}

// roomCopiesDue asks the loop for a drain: a full outbox may have room
// now. Safe from any goroutine; it never blocks. It rides on the
// background signal.
func (h *Hub) roomCopiesDue() {
	h.copiesDue.Store(true)
	select {
	case h.pair.changed <- struct{}{}:
	default: // one is due already
	}
}

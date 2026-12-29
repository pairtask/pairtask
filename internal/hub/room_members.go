package hub

import (
	"context"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// afterRoomRound follows a round that changed rooms across workspaces
// (#663): a leave applied here changes the leaver's membership, which is
// told at the next session, asked for now; a membership kept here changes
// this side's rooms, which the operator's views reread. It runs on the
// link's goroutine, so the event is announced by the Run goroutine.
func (h *Hub) afterRoomRound(contact string, r messaging.Result) {
	if r.RoomLeavesApplied > 0 {
		h.SyncMessages(contact)
	}
	if r.RoomMembersKept > 0 {
		h.RoomsChanged()
	}
	h.ClaimsTold(contact, r.ClaimNoticesStored)
}

// ClaimsTold follows a round that kept claim notices from contact: those on
// messages in rooms here change what everyone reads of them, so the Run
// goroutine announces each message. Safe from any goroutine.
func (h *Hub) ClaimsTold(contact string, notices int) {
	if notices == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), PairingGrace)
	defer cancel()
	messages, err := h.store.RoomMessagesClaimed(ctx, contact, notices)
	if err != nil {
		h.log.Error("claimed room messages unavailable", "error", err)
		return
	}
	h.noteChange(func(w *messageWiring) { w.claimed = append(w.claimed, messages...) })
}

package hub

import (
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
}

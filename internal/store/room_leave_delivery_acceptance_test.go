package store_test

import (
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// Both workspaces have a worker. Only the authenticated sender's
// membership ends. Old leave notices cannot cancel an explicit re-add.
func TestHostedLeaveStopsCopiesOnlyAtItsWorkspace(t *testing.T) {
	f := newRoomCopyFixture(t, 2)
	ctx := context.Background()
	gone, other := f.contacts[0], f.contacts[1]
	notice := messaging.RoomLeave{Room: copyRoom, Agent: "worker", Seq: 2, At: messageAt}
	apply := func(want string) {
		t.Helper()
		reason, err := f.db.PeerMessages().ReceiveRoomLeave(ctx, gone, notice, messageAt)
		pairOK(t, err)
		pairEqual(t, reason, want)
	}
	f.post(t, "both")
	pairEqual(t, f.queued(t, gone), 1)
	apply("")
	f.post(t, "other-only")
	pairEqual(t, f.staged(t, gone), 0)
	pairEqual(t, f.queued(t, gone), 1)
	pairEqual(t, f.queued(t, other), 2)
	pairOK(t, f.db.JoinRemoteRoom(ctx, store.RemoteRoomMember{Room: copyRoom, Contact: gone, Agent: "worker"}))
	notice.Seq = 1
	apply(messaging.RoomLeaveStale)
	f.post(t, "both-again")
	pairEqual(t, f.queued(t, gone), 2)
	pairEqual(t, f.queued(t, other), 3)
}

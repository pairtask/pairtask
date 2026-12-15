package store_test

import (
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

func TestReview663DroppedFirstReply(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx := context.Background()
	key := f.contacts[0]
	host := f.db.PeerMessages()
	initial, err := host.PendingRoomMembers(ctx, key, 10)
	pairOK(t, err)
	if len(initial) != 1 || initial[0].Out() {
		t.Fatalf("bad initial state %v", initial)
	}
	guest := newRoomCopyFixture(t, 1)
	_, err = guest.db.PeerMessages().ReceiveRoomMember(ctx, guest.contacts[0], initial[0], messageAt)
	pairOK(t, err)
	rooms, err := guest.db.AgentHostedRooms(ctx, "worker")
	pairOK(t, err)
	pairEqual(t, len(rooms), 1)
	// Disconnect after guest commit, before SettleRoomMember.
	reason, err := host.ReceiveRoomLeave(ctx, key, messaging.RoomLeave{Room: copyRoom, Agent: "worker", Seq: 1, At: messageAt}, messageAt)
	pairOK(t, err)
	pairEqual(t, reason, "")
	next, err := host.PendingRoomMembers(ctx, key, 10)
	pairOK(t, err)
	checkRemovalAfterLostReply(t, initial[0].Rev, next)
}

func checkRemovalAfterLostReply(t *testing.T, rev uint64, next []messaging.RoomMember) {
	t.Helper()
	pairEqual(t, len(next), 1)
	pairEqual(t, next[0].Out(), true)
	if next[0].Rev <= rev {
		t.Fatalf("guest holds rev %d but removal after lost reply has rev %d", rev, next[0].Rev)
	}
}

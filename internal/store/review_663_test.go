package store_test

import (
	"context"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"testing"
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
	if len(next) != 1 || !next[0].Out() || next[0].Rev <= initial[0].Rev {
		t.Fatalf("guest holds rev %d but host offers no removal after lost reply: %v", initial[0].Rev, next)
	}
}

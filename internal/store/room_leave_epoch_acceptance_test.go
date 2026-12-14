package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

func TestRemoteLeaveEndsWithItsPairing(t *testing.T) {
	f := namespaceFixture(t)
	ctx := context.Background()
	pm := f.db.PeerMessages()
	l := store.RoomLeave{Contact: f.key, Room: "studio", Agent: "recipient"}
	pairOK(t, f.db.LeaveHostedRoom(ctx, l, messageAt))
	_, err := pm.ReceiveRoomLeave(ctx, f.key, messaging.RoomLeave{Room: l.Room, Agent: "other", Seq: 7, At: messageAt}, messageAt)
	pairOK(t, err)
	pending, err := pm.PendingRoomLeaves(ctx, f.key, 10)
	pairOK(t, err)
	pairEqual(t, len(pending), 1)
	namespaceRepair(t, f)
	var n int
	pairOK(t, f.raw.QueryRow("SELECT count(*) FROM room_leaves WHERE contact=?", f.key).Scan(&n))
	pairEqual(t, n, 0)
	namespaceShare(t, f, l.Agent)
	pairOK(t, f.db.LeaveHostedRoom(ctx, l, messageAt.Add(time.Minute)))
	pending, err = pm.PendingRoomLeaves(ctx, f.key, 10)
	pairOK(t, err)
	pairEqual(t, len(pending), 1)
	pairEqual(t, pending[0].Seq, 1)
}

func TestDelayedLeaveReceiptCannotSettleTheNextLeave(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx := context.Background()
	l := store.RoomLeave{Contact: f.contacts[0], Room: copyRoom, Agent: "sender"}
	pm := f.db.PeerMessages()
	pairOK(t, f.db.LeaveHostedRoom(ctx, l, messageAt))
	pairOK(t, f.db.LeaveHostedRoom(ctx, l, messageAt.Add(time.Minute)))
	pairOK(t, pm.SettleRoomLeave(ctx, l.Contact, messaging.RoomLeaveReply{Room: l.Room, Agent: l.Agent, Seq: 1}))
	pending, err := pm.PendingRoomLeaves(ctx, l.Contact, 10)
	pairOK(t, err)
	pairEqual(t, len(pending), 1)
	pairEqual(t, pending[0].Seq, 2)
}

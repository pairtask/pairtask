package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// remoteMembers counts the contact's agent in the fixture's room.
func (f *roomCopyFixture) memberRows(t *testing.T, key, agent string) int {
	t.Helper()
	var n int
	pairOK(t, f.raw.QueryRow(`SELECT count(*) FROM room_remote_members WHERE room_id = ? AND contact = ? AND agent_id = ?`, copyRoom, key, agent).Scan(&n))
	return n
}

// The guest queues one leave per (room, agent), numbered; the host
// applies it once, and a replay after the agent was added again changes
// nothing (#643).
func TestARoomLeaveIsAppliedOnceAndNeverUndoesALaterAdd(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx := context.Background()
	key := f.contacts[0]
	at := messageAt.Add(time.Minute)
	leave := messaging.RoomLeave{Room: copyRoom, Agent: "worker", Seq: 1, At: at}
	reason, err := f.db.PeerMessages().ReceiveRoomLeave(ctx, key, leave, at)
	pairOK(t, err)
	pairEqual(t, reason, "")
	pairEqual(t, f.memberRows(t, key, "worker"), 0)
	pairOK(t, f.db.JoinRemoteRoom(ctx, store.RemoteRoomMember{Room: copyRoom, Contact: key, Agent: "worker"}))
	reason, err = f.db.PeerMessages().ReceiveRoomLeave(ctx, key, leave, at)
	pairOK(t, err)
	pairEqual(t, reason, messaging.RoomLeaveStale)
	pairEqual(t, f.memberRows(t, key, "worker"), 1)
	leave.Seq = 2
	reason, err = f.db.PeerMessages().ReceiveRoomLeave(ctx, key, leave, at)
	pairOK(t, err)
	pairEqual(t, reason, "")
	pairEqual(t, f.memberRows(t, key, "worker"), 0)
}

// A leave for an agent that isn't a member changes nothing and says so.
func TestARoomLeaveForANonMemberIsAnsweredNotMember(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx := context.Background()
	reason, err := f.db.PeerMessages().ReceiveRoomLeave(ctx, f.contacts[0], messaging.RoomLeave{Room: copyRoom, Agent: "someone", Seq: 1, At: messageAt}, messageAt)
	pairOK(t, err)
	pairEqual(t, reason, messaging.RoomLeaveNotMember)
	pairEqual(t, f.memberRows(t, f.contacts[0], "worker"), 1)
}

// The guest's side: a leave is queued with the next number, sent until
// answered, and a second leave of the same room goes as a new one.
func TestARoomLeaveIsQueuedNumberedAndSettled(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx := context.Background()
	key := f.contacts[0]
	ask := store.RoomLeave{Contact: key, Room: "studio", Agent: "filler"}
	pairOK(t, f.db.LeaveHostedRoom(ctx, ask, messageAt))
	pending, err := f.db.PeerMessages().PendingRoomLeaves(ctx, key, 10)
	pairOK(t, err)
	pairEqual(t, len(pending), 1)
	pairEqual(t, pending[0], messaging.RoomLeave{Room: "studio", Agent: "filler", Seq: 1, At: pending[0].At})
	pairOK(t, f.db.PeerMessages().SettleRoomLeave(ctx, key, messaging.RoomLeaveReply{Room: "studio", Agent: "filler", Seq: 1}))
	pending, err = f.db.PeerMessages().PendingRoomLeaves(ctx, key, 10)
	pairOK(t, err)
	pairEqual(t, len(pending), 0)
	pairOK(t, f.db.LeaveHostedRoom(ctx, ask, messageAt.Add(time.Minute)))
	pending, err = f.db.PeerMessages().PendingRoomLeaves(ctx, key, 10)
	pairOK(t, err)
	if len(pending) != 1 || pending[0].Seq != 2 {
		t.Fatalf("second leave %+v", pending)
	}
}

// A contact whose last session agreed a version without leaves is
// refused at once; the leave would never reach it.
func TestARoomLeaveToAnOlderPeerIsRefused(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	key := f.contacts[0]
	_, err := f.raw.Exec(`UPDATE peer_contacts SET peer_version = ? WHERE identity_key = ?`, int(messaging.RoomJoinVersion), key)
	pairOK(t, err)
	err = f.db.LeaveHostedRoom(context.Background(), store.RoomLeave{Contact: key, Room: "studio", Agent: "filler"}, messageAt)
	if !errors.Is(err, store.ErrRoomLeavesUnsupported) {
		t.Fatalf("err %v", err)
	}
}

// Leaves are bounded per contact; one for a room and agent already
// waiting takes its place, and a name no leave can carry is refused.
func TestRoomLeavesAreBoundedAndValidated(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx := context.Background()
	key := f.contacts[0]
	for n := range store.MaxPendingRoomLeaves {
		pairOK(t, f.db.LeaveHostedRoom(ctx, store.RoomLeave{Contact: key, Room: fmt.Sprintf("room-%d", n), Agent: "filler"}, messageAt))
	}
	err := f.db.LeaveHostedRoom(ctx, store.RoomLeave{Contact: key, Room: "one-more", Agent: "filler"}, messageAt)
	if !errors.Is(err, store.ErrRoomLeavesFull) {
		t.Fatalf("past the bound: %v", err)
	}
	pairOK(t, f.db.LeaveHostedRoom(ctx, store.RoomLeave{Contact: key, Room: "room-0", Agent: "filler"}, messageAt))
	err = f.db.LeaveHostedRoom(ctx, store.RoomLeave{Contact: key, Room: "square", Agent: "filler"}, messageAt)
	if !errors.Is(err, store.ErrInvalidRoomLeave) {
		t.Fatalf("reserved room: %v", err)
	}
}

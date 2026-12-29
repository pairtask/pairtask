package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// tellClaimState is what this side answers a host's claims in its room.
func tellClaimState(t *testing.T, f *roomCopyFixture, host string, rev uint64) string {
	t.Helper()
	reason, err := f.db.PeerMessages().ReceiveRoomClaims(context.Background(), host, messaging.RoomClaims{Room: "design",
		Message: messaging.ReplyRef{ID: "question", Author: messaging.ReplyBySender}, Rev: rev, At: messageAt,
		Claims: []messaging.RoomClaim{{Task: protocol.TaskReply, Role: protocol.RoleOwner, State: protocol.ClaimActive, Agent: "host-worker"}}}, messageAt)
	pairOK(t, err)
	return reason
}

// Once the last agent here left, claims are refused, before the host knows
// and after it answered, until the host tells a newer membership.
func TestClaimsOfAHostedRoomEndWithTheLocalLeave(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, host, p := context.Background(), f.contacts[0], f.db.PeerMessages()
	leave := func(agent string) {
		pairOK(t, f.db.LeaveHostedRoom(ctx, store.RoomLeave{Contact: host, Room: "design", Agent: agent}, messageAt))
	}
	in := messaging.RoomMember{Room: "design", Rev: 1, Agents: []string{"filler", "sender"}, At: messageAt}
	pairEqual(t, receive(t, f, host, in), "")
	leave("sender")
	pairEqual(t, tellClaimState(t, f, host, 1), "") // the other one is still in
	leave("filler")
	pairEqual(t, tellClaimState(t, f, host, 2), messaging.RoomClaimsStale)
	for _, agent := range in.Agents {
		pairOK(t, p.SettleRoomLeave(ctx, host, messaging.RoomLeaveReply{Room: "design", Agent: agent, Seq: 1}))
	}
	pairEqual(t, tellClaimState(t, f, host, 2), messaging.RoomClaimsStale)
	in.Rev = 2
	pairEqual(t, receive(t, f, host, in), "")
	pairEqual(t, tellClaimState(t, f, host, 2), "")
}

// A member that left and was added again before the next session is told
// its membership anew, though it reads the same as before.
func TestAMemberAddedBackAfterItsLeaveIsToldAgain(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, guest := context.Background(), f.contacts[0]
	answer(t, f, guest, told(t, f, guest))
	at := messageAt.Add(time.Minute)
	reason, err := f.db.PeerMessages().ReceiveRoomLeave(ctx, guest, messaging.RoomLeave{Room: copyRoom, Agent: "worker", Seq: 1, At: at}, at)
	pairOK(t, err)
	pairEqual(t, reason, "")
	pairOK(t, f.db.JoinRemoteRoom(ctx, store.RemoteRoomMember{Room: copyRoom, Contact: guest, Agent: "worker"}))
	pairEqual(t, summary(told(t, f, guest)), copyRoom+" person=0 agents=worker rev=2")
}

//go:build linux

package server

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRoomGuestRejoinDoesNotExposeAClaimFromItsPreviousMembership(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	f.guests[0].host.shareRemoteAgents(t, hostClaimAgent)
	f.post(t)
	v := f.guests[0]
	operatorEqual(t, "host takes the reply", f.change(protocol.TypeClaimSet, protocol.TaskReply, "Reply").text("type"), protocol.TypeClaimResult)
	awaitGuestClaim(t, v, hostClaimAgent, protocol.TaskReply)
	v.link.setOffline(true)
	leave := roomOperator(v.guest.f.operatorFixture, map[string]any{
		"type": "operator_room", "room_op": protocol.RoomOpLeaveHosted, "room": guestClaimRoom,
		"contact_key": v.guest.key, "agent_id": guestClaimAgent,
	})
	operatorEqual(t, "guest's local leave is accepted", leave.text("type"), protocol.TypeOperatorRoomResult)
	ctx := context.Background()
	guest, host := v.guest.f.st.PeerMessages(), f.host.st.PeerMessages()
	leaves, err := guest.PendingRoomLeaves(ctx, v.guest.key, 16)
	operatorNoError(t, err)
	operatorEqual(t, "one local leave awaits the host", len(leaves), 1)
	out := leaves[0]
	reason, err := host.ReceiveRoomLeave(ctx, v.host.key, out, time.Now())
	operatorNoError(t, err)
	operatorEqual(t, "host accepts the leave", reason, "")
	operatorNoError(t, guest.SettleRoomLeave(ctx, v.guest.key, messaging.RoomLeaveReply{Room: out.Room, Agent: out.Agent, Seq: out.Seq}))
	operatorEqual(t, "the former holder releases while the guest is away", f.change(protocol.TypeClaimRelease, protocol.TaskReply, "").text("type"), protocol.TypeClaimResult)
	v.host.remoteRoomMember("add", guestClaimRoom, guestClaimAgent)
	members, err := host.PendingRoomMembers(ctx, v.host.key, 16)
	operatorNoError(t, err)
	operatorEqual(t, "host owes the new membership", len(members), 1)
	reason, err = guest.ReceiveRoomMember(ctx, v.guest.key, members[0], time.Now())
	operatorNoError(t, err)
	operatorEqual(t, "guest receives the new membership before the next claims frame", reason, "")
	view := v.read(t)
	if _, found := guestClaimFor(t, view, hostClaimAgent, protocol.TaskReply); found {
		t.Fatalf("new membership made the old claim visible again: %s", sessionJSON(view))
	}
}

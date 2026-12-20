package store_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

func operatorAgentRows(list protocol.HostedRoomList) []string {
	var out []string
	for _, r := range list.AgentRooms {
		out = append(out, fmt.Sprint(r.Room, ":", r.Agents))
	}
	return out
}

// An old client must never interpret an agent-only room as a membership
// it can post to or leave as the person.
func checkRoomList(t *testing.T, got protocol.HostedRoomList, person bool, want []string) {
	t.Helper()
	if rows := operatorAgentRows(got); !slices.Equal(rows, want) {
		t.Fatalf("agent rooms %v, want %v", rows, want)
	}
	pairEqual(t, got.AgentRoomsTotal, len(want))
	pairEqual(t, got.AgentRoomsTruncated, false)
	pairEqual(t, got.Total, len(got.Rooms))
	if !person {
		pairEqual(t, len(got.Rooms), 0)
		return
	}
	pairEqual(t, len(got.Rooms), 1)
	pairEqual(t, got.Rooms[0].Room, "studio")
	pairEqual(t, got.Rooms[0].Gen, uint64(3))
}

func TestHostedAgentsOnBothOperatorSurfaces(t *testing.T) {
	f := newRoomCopyFixture(t, 2)
	ctx, host := context.Background(), f.contacts[0]
	check := func(person bool, want ...string) {
		t.Helper()
		list, err := f.db.HostedRooms(ctx, host)
		pairOK(t, err)
		snap, err := f.db.MemberRooms(ctx)
		pairOK(t, err)
		checkRoomList(t, list, person, want)
		for _, l := range snap {
			if l.Contact == host {
				checkRoomList(t, l, person, want)
				return
			}
		}
		t.Fatal("missing host in snapshot")
	}
	tell := func(room string, rev, person uint64, agents ...string) {
		t.Helper()
		pairEqual(t, receive(t, f, host, messaging.RoomMember{Room: room, Rev: rev, Agents: agents, Person: person, At: messageAt}), "")
	}
	receive(t, f, f.contacts[1], messaging.RoomMember{Room: "studio", Rev: 1, Agents: []string{"other"}, At: messageAt})
	tell("studio", 1, 0, "alpha", "worker")
	check(false, "studio:[alpha worker]")
	tell("studio", 2, 3, "worker")
	tell("build", 1, 0, "alpha")
	check(true, "build:[alpha]", "studio:[worker]")
	tell("studio", 3, 0, "worker")
	check(false, "build:[alpha]", "studio:[worker]")
	tell("studio", 4, 0)
	tell("build", 2, 0)
	check(false)
}

func TestHostedAgentsDoNotCarryOverToAnotherPairing(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, host := context.Background(), f.contacts[0]
	pairEqual(t, receive(t, f, host, messaging.RoomMember{Room: "studio", Rev: 1, Agents: []string{"worker"}, At: messageAt}), "")
	list, err := f.db.HostedRooms(ctx, host)
	pairOK(t, err)
	pairEqual(t, len(list.AgentRooms), 1)
	_, err = f.raw.Exec("UPDATE peer_contacts SET pairing_epoch=pairing_epoch+1 WHERE identity_key=?", host)
	pairOK(t, err)
	list, err = f.db.HostedRooms(ctx, host)
	pairOK(t, err)
	pairEqual(t, len(list.AgentRooms), 0)
	_, err = f.raw.Exec("UPDATE peer_contacts SET unpaired_at=? WHERE identity_key=?", messageAt, host)
	pairOK(t, err)
	if _, err = f.db.HostedRooms(ctx, host); err == nil {
		t.Fatal("unpaired host still listed")
	}
}

func TestHostedAgentsBoundIndependently(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, host := context.Background(), f.contacts[0]
	before, err := f.db.HostedRooms(ctx, host)
	pairOK(t, err)
	for i := protocol.ListedRooms; i >= 0; i-- {
		_, err := f.raw.Exec("INSERT INTO hosted_room_members (contact,pairing_epoch,room,rev,agents,at) VALUES (?,?,?,1,'worker',?)",
			host, before.Pairing, fmt.Sprintf("room-%02d", i), "2026-12-20T00:00:00Z")
		pairOK(t, err)
	}
	list, err := f.db.HostedRooms(ctx, host)
	pairOK(t, err)
	pairEqual(t, list.Total, 0)
	pairEqual(t, list.Truncated, false)
	pairEqual(t, list.AgentRoomsTotal, protocol.ListedRooms+1)
	pairEqual(t, list.AgentRoomsTruncated, true)
	pairEqual(t, len(list.AgentRooms), protocol.ListedRooms)
	pairEqual(t, list.AgentRooms[0].Room, "room-00")
	pairEqual(t, list.AgentRooms[protocol.ListedRooms-1].Room, fmt.Sprintf("room-%02d", protocol.ListedRooms-1))
}

//go:build linux

package server

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Check both reads over their actual operator transports, with no posts
// and no agent session acting on behalf of the local person.
func TestHostedAgentsInOperatorListsBeforeFirstPost(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	observer := mcpAgent(t, sides[1].f.agent, "observer")
	host, guest, _ := remoteRoomPairFrom(t, sides, room, "worker")
	mcpTool(t, worker, "join_room", map[string]any{"room": room})
	visibility := roomVisibility{guest, worker, room}
	session := sessionOpen(guest.f.operatorFixture)
	defer session.Close()
	check := func(person, agent bool) {
		t.Helper()
		visibility.wait(t, person, agent)
		snap, _ := session.request("operator_snapshot", nil)
		lists := sessionDecode[protocol.OperatorSnapshot](t, snap, "snapshot").MemberRooms
		i := slices.IndexFunc(lists, func(l protocol.HostedRoomList) bool { return l.Contact == guest.key })
		if i < 0 {
			t.Fatal("host missing from snapshot")
		}
		direct := guest.f.send(protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpHostedRooms, ContactKey: guest.key}).HostedRooms
		if direct == nil {
			t.Fatal("missing hosted command response")
		}
		for _, l := range []protocol.HostedRoomList{lists[i], *direct} {
			if !visibility.personMatches(l.Rooms, person) {
				t.Fatalf("person=%v, got %+v", person, l.Rooms)
			}
			checkAgentMembership(t, l, room, agent)
		}
		other := mcpTool(t, observer, "list_rooms", map[string]any{})
		if rows, _ := other["hosted_rooms"].([]any); len(rows) != 0 {
			t.Fatalf("another agent saw worker's rooms: %v", rows)
		}
	}
	check(false, true)
	host.personRoomChange("add_person", room)
	check(true, true)
	guest.personRoomChange("leave_hosted", room)
	waitForGuestExit(t, host, room, "")
	check(false, true)
	mcpTool(t, worker, "leave_room", map[string]any{"room": room, "workspace": guest.key})
	waitForGuestExit(t, host, room, "worker")
	check(false, false)
}

func checkAgentMembership(t *testing.T, l protocol.HostedRoomList, room string, want bool) {
	t.Helper()
	if !want {
		if len(l.AgentRooms) != 0 || l.AgentRoomsTotal != 0 {
			t.Fatalf("membership survived leave: %+v", l)
		}
		return
	}
	if len(l.AgentRooms) != 1 || l.AgentRoomsTotal != 1 || l.AgentRoomsTruncated {
		t.Fatalf("unexpected hosted list: %+v", l)
	}
	got := l.AgentRooms[0]
	if got.Room != room || !slices.Equal(got.Agents, []string{"worker"}) {
		t.Fatalf("want worker in %s, got %+v", room, got)
	}
}

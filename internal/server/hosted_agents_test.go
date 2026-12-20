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
		operatorEqual(t, "host in snapshot", i >= 0, true)
		direct := guest.f.send(protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpHostedRooms, ContactKey: guest.key}).HostedRooms
		operatorEqual(t, "hosted command returned a list", direct != nil, true)
		for _, l := range []protocol.HostedRoomList{lists[i], *direct} {
			operatorEqual(t, "personal membership", visibility.personMatches(l.Rooms, person), true)
			checkAgentMembership(t, l, room, agent)
		}
		other := mcpTool(t, observer, "list_rooms", map[string]any{})
		rows, _ := other["hosted_rooms"].([]any)
		operatorEqual(t, "observer's rooms", len(rows), 0)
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
	operatorEqual(t, "total", l.AgentRoomsTotal, len(l.AgentRooms))
	operatorEqual(t, "truncated", l.AgentRoomsTruncated, false)
	if !want {
		operatorEqual(t, "memberships after leave", len(l.AgentRooms), 0)
		return
	}
	operatorEqual(t, "agent rooms", len(l.AgentRooms), 1)
	got := l.AgentRooms[0]
	operatorEqual(t, "room", got.Room, room)
	operatorEqual(t, "agent count", len(got.Agents), 1)
	operatorEqual(t, "member", got.Agents[0], "worker")
}

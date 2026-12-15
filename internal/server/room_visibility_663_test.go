//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
)

// No room posts are needed to discover membership. The namesake on the
// guest is independent and survives both kinds of removal.
func TestRoomVisibility663(t *testing.T) {
	for _, end := range []string{"person leaves first", "agent leaves first", "host removes both", "host deletes room"} {
		t.Run(end, func(t *testing.T) {
			const room = "engineering"
			sides := newInstantPair(t).sides()
			worker := mcpAgent(t, sides[1].f.agent, "worker")
			host, guest, _ := remoteRoomPairFrom(t, sides, room, "worker")
			mcpTool(t, worker, "join_room", map[string]any{"room": room})
			visibility := roomVisibility{guest, worker, room}
			check := func(person, agent bool) {
				t.Helper()
				visibility.wait(t, person, agent)
			}
			leavePerson := func() { guest.personRoomChange("leave_hosted", room); waitForGuestExit(t, host, room, "") }
			leaveAgent := func() {
				mcpTool(t, worker, "leave_room", map[string]any{"room": room, "workspace": guest.key})
				waitForGuestExit(t, host, room, "worker")
			}
			if end == "person leaves first" {
				check(false, true)
			}
			host.personRoomChange("add_person", room)
			check(true, true)
			switch end {
			case "person leaves first":
				leavePerson()
				check(false, true)
				leaveAgent()
			case "agent leaves first":
				leaveAgent()
				check(true, false)
				leavePerson()
			case "host removes both":
				host.remoteRoomMember("remove", room, "worker")
				check(true, false)
				host.personRoomChange("remove_person", room)
			case "host deletes room":
				roomChange(host.f.operatorFixture, "delete", "", room)
			}
			check(false, false)
		})
	}
}

type roomVisibility struct {
	guest  instantSide
	worker *mcp.ClientSession
	room   string
}

func (v roomVisibility) wait(t *testing.T, person, agent bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		people := v.personRooms(t)
		rows := v.agentRooms(t)
		if v.personMatches(people, person) && v.agentMatches(rows, agent) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("want person=%t agent=%t, got person=%+v agent=%v", person, agent, people, rows)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (v roomVisibility) personRooms(t *testing.T) []protocol.HostedRoom {
	t.Helper()
	reply := v.guest.f.send(protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpHostedRooms, ContactKey: v.guest.key})
	if reply.HostedRooms == nil || reply.HostedRooms.Contact != v.guest.key {
		t.Fatalf("missing hosted list for guest: %+v", reply.HostedRooms)
	}
	return reply.HostedRooms.Rooms
}

func (v roomVisibility) agentRooms(t *testing.T) map[string]any {
	t.Helper()
	rows := mcpTool(t, v.worker, "list_rooms", map[string]any{})
	local, _ := rows["rooms"].([]any)
	if len(local) != 1 || local[0] != v.room {
		t.Fatalf("local namesake changed: %v", rows)
	}
	return rows
}

func (v roomVisibility) personMatches(rooms []protocol.HostedRoom, want bool) bool {
	if !want {
		return len(rooms) == 0
	}
	return len(rooms) == 1 && rooms[0].Room == v.room
}

func (v roomVisibility) agentMatches(rows map[string]any, want bool) bool {
	hosted, _ := rows["hosted_rooms"].([]any)
	if !want {
		return len(hosted) == 0
	}
	if len(hosted) != 1 {
		return false
	}
	row, _ := hosted[0].(map[string]any)
	return row["room"] == v.room && row["workspace"] == v.guest.key
}

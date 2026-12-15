//go:build linux

package server

import (
	"testing"
	"time"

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
			check := func(person, agent bool) {
				t.Helper()
				deadline := time.Now().Add(4 * time.Second)
				for {
					reply := guest.f.send(protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpHostedRooms, ContactKey: guest.key})
					if reply.HostedRooms == nil || reply.HostedRooms.Contact != guest.key {
						t.Fatalf("missing hosted list for guest: %+v", reply.HostedRooms)
					}
					people := reply.HostedRooms.Rooms
					rows := mcpTool(t, worker, "list_rooms", map[string]any{})
					local, _ := rows["rooms"].([]any)
					if len(local) != 1 || local[0] != room {
						t.Fatalf("local namesake changed: %v", rows)
					}
					hosted, _ := rows["hosted_rooms"].([]any)
					hasPerson := len(people) == 1 && people[0].Room == room
					hasAgent := false
					if len(hosted) == 1 {
						row, _ := hosted[0].(map[string]any)
						hasAgent = row["room"] == room && row["workspace"] == guest.key
					}
					if hasPerson == person && hasAgent == agent && (person || len(people) == 0) && (agent || len(hosted) == 0) {
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("want person=%t agent=%t, got person=%+v agent=%v", person, agent, people, rows)
					}
					time.Sleep(50 * time.Millisecond)
				}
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

package hub

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestHostedAgentsEscapedNamesFitOneHostResponse(t *testing.T) {
	list := protocol.HostedRoomList{Contact: "host", Pairing: 5, Rooms: []protocol.HostedRoom{{Room: "mine", Gen: 3}}, Total: 1}
	for i := 0; i < protocol.ListedRooms; i++ {
		r := protocol.HostedRoomAgents{Room: fmt.Sprintf("room-%02d", i)}
		for j := 0; j < protocol.ListedRoomMembers; j++ {
			r.Agents = append(r.Agents, fmt.Sprintf("agent-%02d-%s", j, strings.Repeat("&", 105)))
		}
		list.AgentRooms = append(list.AgentRooms, r)
	}
	list.AgentRoomsTotal = len(list.AgentRooms)
	got := hostedResult("request", list)
	if encodedLen(got)+snapshotReserve > protocol.MaxFrameBytes {
		t.Fatal("oversize hosted_rooms response")
	}
	h := got.HostedRooms
	if !h.AgentRoomsTruncated || h.AgentRoomsTotal != len(list.AgentRooms) || len(h.AgentRooms) == 0 {
		t.Fatalf("want a visible partial list, got %d/%d", len(h.AgentRooms), h.AgentRoomsTotal)
	}
	if h.Truncated || h.Total != 1 || h.Rooms[0].Gen != 3 {
		t.Fatal("agent list displaced personal membership")
	}
}

// Several busy hosts can together exceed the snapshot's frame, even
// when each separate hosted_rooms response is within bounds.
func TestHostedAgentsSnapshotFitsFrame(t *testing.T) {
	var snap protocol.OperatorSnapshot
	for i := 0; i < 8; i++ {
		list := protocol.HostedRoomList{Contact: fmt.Sprintf("sha256:%064x", i), Pairing: 1, Rooms: []protocol.HostedRoom{{Room: "personal", Gen: 2}}, Total: 1}
		for j := 0; j < protocol.ListedRooms; j++ {
			room := protocol.HostedRoomAgents{Room: fmt.Sprintf("dev-%02d", j)}
			for k := 0; k < protocol.ListedRoomMembers; k++ {
				room.Agents = append(room.Agents, fmt.Sprintf("agent-%02d-%s", k, strings.Repeat("x", 48)))
			}
			list.AgentRooms = append(list.AgentRooms, room)
		}
		list.AgentRoomsTotal = len(list.AgentRooms)
		snap.MemberRooms = append(snap.MemberRooms, list)
	}
	bounded, err := fitSnapshot(snap)
	if err != nil {
		t.Fatal(err)
	}
	frame, err := json.Marshal(protocol.Message{Type: protocol.TypeOperatorSnapshot, RequestID: strings.Repeat("x", 128), Snapshot: &bounded})
	if err != nil {
		t.Fatal(err)
	}
	if len(frame)+1 > protocol.MaxFrameBytes {
		t.Fatalf("operator snapshot over budget: %d bytes", len(frame))
	}
	if len(bounded.MemberRooms) != 8 {
		t.Fatal("host missing")
	}
	for _, l := range bounded.MemberRooms {
		if len(l.Rooms) != 1 || l.Rooms[0].Gen != 2 {
			t.Fatal("lost personal membership")
		}
		if l.AgentRoomsTotal != protocol.ListedRooms || l.AgentRoomsTruncated != (len(l.AgentRooms) < l.AgentRoomsTotal) {
			t.Fatal("hidden truncation")
		}
	}
}

package hub

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// One personal membership alongside the maximum number of agent rooms.
func busyHost(i int, suffix string) protocol.HostedRoomList {
	list := protocol.HostedRoomList{
		Contact: fmt.Sprintf("sha256:%064x", i), Pairing: 1,
		Rooms: []protocol.HostedRoom{{Room: "personal", Gen: 2}}, Total: 1,
	}
	for j := 0; j < protocol.ListedRooms; j++ {
		room := protocol.HostedRoomAgents{Room: fmt.Sprintf("dev-%02d", j)}
		for k := 0; k < protocol.ListedRoomMembers; k++ {
			room.Agents = append(room.Agents, fmt.Sprintf("agent-%02d-%s", k, suffix))
		}
		list.AgentRooms = append(list.AgentRooms, room)
	}
	list.AgentRoomsTotal = len(list.AgentRooms)
	return list
}

func checkBusyHost(t *testing.T, h protocol.HostedRoomList) {
	t.Helper()
	assertStatusEqual(t, "personal total", h.Total, 1)
	assertStatusEqual(t, "personal truncation", h.Truncated, false)
	assertStatusEqual(t, "personal rooms", len(h.Rooms), 1)
	assertStatusEqual(t, "personal generation", h.Rooms[0].Gen, uint64(2))
	assertStatusEqual(t, "agent total", h.AgentRoomsTotal, protocol.ListedRooms)
	assertStatusEqual(t, "agent truncation", h.AgentRoomsTruncated, len(h.AgentRooms) < h.AgentRoomsTotal)
}

func TestHostedAgentsEscapedNamesFitOneHostResponse(t *testing.T) {
	list := busyHost(0, strings.Repeat("&", 105))
	got := hostedResult("request", list)
	if encodedLen(got)+snapshotReserve > protocol.MaxFrameBytes {
		t.Fatal("oversize hosted_rooms response")
	}
	h := got.HostedRooms
	checkBusyHost(t, *h)
	if !h.AgentRoomsTruncated || len(h.AgentRooms) == 0 {
		t.Fatalf("want a visible partial list, got %d/%d", len(h.AgentRooms), h.AgentRoomsTotal)
	}
}

// Several busy hosts can together exceed the snapshot's frame, even
// when each separate hosted_rooms response is within bounds.
func TestHostedAgentsSnapshotFitsFrame(t *testing.T) {
	var snap protocol.OperatorSnapshot
	for i := 0; i < 8; i++ {
		snap.MemberRooms = append(snap.MemberRooms, busyHost(i, strings.Repeat("x", 48)))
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
	assertStatusEqual(t, "hosts retained", len(bounded.MemberRooms), 8)
	for _, h := range bounded.MemberRooms {
		checkBusyHost(t, h)
	}
}

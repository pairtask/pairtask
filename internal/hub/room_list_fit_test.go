package hub

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A full listing (64 rooms, each with 64 agents, remote agents and people
// with long names) still fits one frame: rooms drop from the end, and the
// listing says it was cut.
func TestRoomListFitsOneFrame(t *testing.T) {
	list := protocol.RoomList{Total: protocol.ListedRooms}
	for r := range protocol.ListedRooms {
		room := protocol.RoomInfo{ID: fmt.Sprintf("room-%02d", r), MembersTotal: protocol.ListedRoomMembers, PeopleTotal: protocol.ListedRoomMembers}
		for m := range protocol.ListedRoomMembers {
			key := "sha256:" + strings.Repeat(fmt.Sprintf("%x", m%16), 64)
			name := strings.Repeat("n", 64)
			room.Members = append(room.Members, fmt.Sprintf("agent-%02d-", m)+strings.Repeat("a", 50))
			room.RemoteMembers = append(room.RemoteMembers, protocol.RoomRemoteMember{Agent: strings.Repeat("r", 60), Contact: key, Workspace: name})
			room.People = append(room.People, protocol.RoomPerson{Contact: key, Workspace: name, Since: "2026-12-15T01:02:03.123456789Z"})
		}
		list.Rooms = append(list.Rooms, room)
	}
	fitted := fitRoomList(list, strings.Repeat("i", 128))
	data, err := json.Marshal(protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: strings.Repeat("i", 128), RoomList: &fitted})
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > protocol.MaxFrameBytes || !fitted.Truncated || len(fitted.Rooms) == 0 || len(fitted.Rooms) == protocol.ListedRooms {
		t.Fatalf("%d bytes, %d rooms, truncated %t", len(data), len(fitted.Rooms), fitted.Truncated)
	}
	if small := fitRoomList(protocol.RoomList{Rooms: list.Rooms[:1], Total: 1}, "x"); small.Truncated || len(small.Rooms) != 1 {
		t.Fatalf("a listing that fits was cut: %+v", small.Truncated)
	}
}

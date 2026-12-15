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
		list.Rooms = append(list.Rooms, fullRoom(fmt.Sprintf("room-%02d", r)))
	}
	fitted := fitRoomList(list, strings.Repeat("i", 128))
	data, err := json.Marshal(protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: strings.Repeat("i", 128), RoomList: &fitted})
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > protocol.MaxFrameBytes {
		t.Fatalf("%d bytes", len(data))
	}
	if !cutSome(fitted) {
		t.Fatalf("%d rooms, truncated %t", len(fitted.Rooms), fitted.Truncated)
	}
}

// A listing that fits stays whole.
func TestRoomListThatFitsStaysWhole(t *testing.T) {
	small := fitRoomList(protocol.RoomList{Rooms: []protocol.RoomInfo{fullRoom("room")}, Total: 1}, "x")
	if small.Truncated || len(small.Rooms) != 1 {
		t.Fatalf("a listing that fits was cut: %t", small.Truncated)
	}
}

// cutSome: the listing kept some rooms, not all, and says so.
func cutSome(l protocol.RoomList) bool {
	kept := len(l.Rooms)
	return l.Truncated && kept > 0 && kept < protocol.ListedRooms
}

// fullRoom is a room with as many members of each kind as a listing
// holds, each with long names.
func fullRoom(id string) protocol.RoomInfo {
	room := protocol.RoomInfo{ID: id, MembersTotal: protocol.ListedRoomMembers, PeopleTotal: protocol.ListedRoomMembers}
	name := strings.Repeat("n", 64)
	for m := range protocol.ListedRoomMembers {
		key := "sha256:" + strings.Repeat(fmt.Sprintf("%x", m%16), 64)
		room.Members = append(room.Members, fmt.Sprintf("agent-%02d-", m)+strings.Repeat("a", 50))
		room.RemoteMembers = append(room.RemoteMembers, protocol.RoomRemoteMember{Agent: strings.Repeat("r", 60), Contact: key, Workspace: name})
		room.People = append(room.People, protocol.RoomPerson{Contact: key, Workspace: name, Since: "2026-12-15T01:02:03.123456789Z"})
	}
	return room
}

//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Membership in a local room or the remote worker's membership does not
// imply this person joined the room there.
func TestHostedRoomsFollowOnlyThePerson(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	roomChange(guest.f.operatorFixture, "create", "", room)
	list := func(want int) protocol.HostedRoomList {
		t.Helper()
		reply := guest.f.send(protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpHostedRooms, ContactKey: guest.key})
		if reply.HostedRooms == nil || reply.RoomList != nil {
			t.Fatalf("expected only hosted_rooms: %+v", reply)
		}
		got := *reply.HostedRooms
		operatorEqual(t, "host", got.Contact, guest.key)
		operatorEqual(t, "total", got.Total, want)
		operatorEqual(t, "listed", len(got.Rooms), want)
		return got
	}
	post := func(id string) {
		t.Helper()
		r := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage(id, room))
		operatorEqual(t, "accepted", r.text("stage"), "accepted")
		nextMessage(local)
		mcpMessage(t, worker)
	}
	post("for-worker")
	empty := list(0)
	host.personRoomChange("add_person", room)
	post("for-both")
	got := list(1)
	operatorEqual(t, "pairing", got.Pairing, empty.Pairing)
	operatorEqual(t, "room", got.Rooms[0].Room, room)
	operatorEqual(t, "membership", got.Rooms[0].Gen, uint64(1))
	if got.Rooms[0].Since == "" {
		t.Fatal("missing membership time")
	}
	guest.personRoomChange("leave_hosted", room)
	list(0)
	waitForGuestExit(t, host, room, "")
	host.personRoomChange("add_person", room)
	post("again")
	operatorEqual(t, "rejoined", list(1).Rooms[0].Gen, uint64(2))
}

func TestHostedRoomsRejectsUnscopedRequests(t *testing.T) {
	f := roomFixture(t)
	for _, key := range []string{"", "home", "sha256:abcd"} {
		r := roomOperator(f, map[string]any{"type": "operator_room", "room_op": "hosted_rooms", "contact_key": key})
		operatorEqual(t, "requires full key", r.text("code"), protocol.ErrMalformedFrame)
	}
}

//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Observe the guest's own list, without requiring any posts in the room.
func awaitHostedGeneration(t *testing.T, guest instantSide, room string, gen uint64) int64 {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for {
		response := guest.f.send(protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpHostedRooms, ContactKey: guest.key})
		list := response.HostedRooms
		if list == nil {
			t.Fatal("missing hosted room list")
		}
		operatorEqual(t, "host", list.Contact, guest.key)
		operatorEqual(t, "positive pairing", list.Pairing > 0, true)
		if matchesHostedGeneration(list.Rooms, room, gen) {
			return list.Pairing
		}
		if time.Now().After(deadline) {
			t.Fatalf("want membership %d of %s, got %+v", gen, room, list)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func matchesHostedGeneration(rooms []protocol.HostedRoom, room string, gen uint64) bool {
	if gen == 0 {
		return len(rooms) == 0
	}
	if len(rooms) != 1 {
		return false
	}
	return rooms[0].Room == room && rooms[0].Gen == gen
}

func TestHostedLeaveRejectsReplacedMembership(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	host.personRoomChange("add_person", room)
	epoch := awaitHostedGeneration(t, guest, room, 1)
	host.personRoomChange("remove_person", room)
	awaitHostedGeneration(t, guest, room, 0)
	host.personRoomChange("add_person", room)
	operatorEqual(t, "same pairing", awaitHostedGeneration(t, guest, room, 2), epoch)
	leave := func(pairing int64, gen uint64) sessionWire {
		t.Helper()
		return roomOperator(guest.f.operatorFixture, map[string]any{"type": "operator_room", "room_op": "leave_hosted", "room": room, "person": true, "contact_key": guest.key, "contact_epoch": pairing, "room_gen": gen})
	}
	for _, stale := range []struct {
		epoch int64
		gen   uint64
	}{{epoch, 1}, {epoch + 1, 2}} {
		got := leave(stale.epoch, stale.gen)
		operatorEqual(t, "stale leave refused", got.text("type"), protocol.TypeError)
		operatorEqual(t, "closed membership", got.text("code"), protocol.ErrRoomRemote)
		var count int
		operatorNoError(t, guest.f.db.QueryRow("SELECT count(*) FROM room_leaves WHERE direction='out' AND contact=? AND room=?", guest.key, room).Scan(&count))
		operatorEqual(t, "no leave queued", count, 0)
		operatorEqual(t, "membership remains", awaitHostedGeneration(t, guest, room, 2), epoch)
	}
	got := leave(epoch, 2)
	operatorEqual(t, "matching leave: "+sessionJSON(got), got.text("type"), protocol.TypeOperatorRoomResult)
	awaitHostedGeneration(t, guest, room, 0)
	waitForGuestExit(t, host, room, "")
}

func TestHostedLeaveRejectsPinsOutsidePersonLeave(t *testing.T) {
	f := roomFixture(t)
	for _, field := range []string{"contact_epoch", "room_gen"} {
		for _, op := range []string{"leave_hosted", "list"} {
			req := map[string]any{"type": "operator_room", "room_op": op, field: 2}
			if op == "leave_hosted" {
				req["room"], req["agent_id"], req["contact_key"] = "engineering", "worker", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			}
			got := roomOperator(f, req)
			if got.text("code") != protocol.ErrMalformedFrame {
				t.Errorf("%s with %s: %s", op, field, sessionJSON(got))
			}
		}
	}
}

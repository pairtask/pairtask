//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// waitingRooms reads which rooms wait for f's person.
func waitingRooms(f *operatorFixture, op map[string]any) []protocol.RoomWaiting {
	f.t.Helper()
	req := map[string]any{"type": "operator_room", "room_op": protocol.RoomOpWaiting}
	for k, v := range op {
		req[k] = v
	}
	got := roomOperator(f, req)
	operatorEqual(f.t, "waiting: "+sessionJSON(got), got.text("type"), "operator_room_result")
	return sessionDecode[protocol.RoomsWaiting](f.t, got, "rooms_waiting").Rooms
}

// oneWaits is the only room that waits.
func oneWaits(t *testing.T, rooms []protocol.RoomWaiting) protocol.RoomWaiting {
	t.Helper()
	if len(rooms) != 1 {
		t.Fatalf("%d rooms wait, want 1: %+v", len(rooms), rooms)
	}
	return rooms[0]
}

// tagPost is a post that tags one member of its room.
type tagPost struct{ id, room, target string }

// tagRoom has author send p.
func tagRoom(t *testing.T, author *sessionProbe, p tagPost) {
	t.Helper()
	post := roomScope(p.id, p.room)
	post["mentions"] = []string{p.target}
	out := roomSend(author, post)
	operatorEqual(t, "post accepted: "+sessionJSON(out), out.text("stage"), protocol.StageAccepted)
}

func TestARoomHereWaitsUntilItsTagsAreAcknowledged(t *testing.T) {
	f := roomFixture(t)
	author, _ := roomPeer(f, "alpha-one", protocol.Version)
	roomSend(author, roomScope("plain", "alpha"))
	operatorEqual(t, "a plain post waits for nobody", len(waitingRooms(f, nil)), 0)
	tagRoom(t, author, tagPost{"first", "alpha", protocol.OperatorID})
	tagRoom(t, author, tagPost{"second", "alpha", protocol.OperatorID})
	r := oneWaits(t, waitingRooms(f, nil))
	operatorEqual(t, "the room", r.Contact+"#"+r.Room, "#alpha")
	operatorEqual(t, "both tags count once each", r.Tags, 2)
	operatorEqual(t, "their one author", len(r.By) == 1 && r.By[0] == protocol.RoomTagger{Agent: "alpha-one"}, true)
	operatorEqual(t, "nobody was added", r.AddedAt == nil && r.Since != nil, true)
	inboxReceived(f, "first", "second")
	inboxAck(f, "first")
	r = oneWaits(t, waitingRooms(f, nil))
	operatorEqual(t, "one is left", r.Tags, 1)
	other, _ := roomPeer(f, "alpha-two", protocol.Version)
	waitingRooms(f, map[string]any{"room_op": protocol.RoomOpSeen, "room": "alpha", "seq": 1 << 40})
	operatorEqual(t, "all seen", len(waitingRooms(f, nil)), 0)
	tagRoom(t, other, tagPost{"third", "alpha", protocol.OperatorID})
	left := waitingRooms(f, map[string]any{"room_op": protocol.RoomOpSeen, "room": "alpha", "seq": r.Through})
	operatorEqual(t, "a tag after what was seen goes on waiting, however far that claimed to be", oneWaits(t, left).Tags, 1)
	inboxReceived(f, "third")
	inboxAck(f, "third")
	operatorEqual(t, "nothing waits once acknowledged", len(waitingRooms(f, nil)), 0)
}

func TestAnotherMachinesRoomWaitsAsAddedAndTagged(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	author, _ := roomPeer(host.f.operatorFixture, "author", protocol.Version, room)
	host.shareRemoteAgents(t, "author")
	host.personRoomChange("add_person", room)
	tagRoom(t, author, tagPost{"look", room, "operator@" + host.key})
	guest.awaitPersonRoomCopy(room, "look")

	r := oneWaits(t, waitingRooms(guest.f.operatorFixture, nil))
	operatorEqual(t, "the host's room", r.Contact == guest.key && r.Room == room, true)
	operatorEqual(t, "added and tagged", r.AddedAt != nil && r.Tags == 1, true)
	operatorEqual(t, "who tagged", r.By[0], protocol.RoomTagger{Agent: "author", Contact: guest.key})

	seen := map[string]any{"room_op": protocol.RoomOpSeen, "room": room, "contact_key": guest.key, "seq": r.Through, "room_gen": r.Gen, "contact_epoch": r.Pairing}
	operatorEqual(t, "nothing waits once seen", len(waitingRooms(guest.f.operatorFixture, seen)), 0)

	roomSend(author, roomScope("later", room))
	guest.awaitPersonRoomCopy(room, "later")
	operatorEqual(t, "a later plain post brings neither back", len(waitingRooms(guest.f.operatorFixture, nil)), 0)
	host.personRoomChange("remove_person", room)
	guest.awaitWaiting(false)
	host.personRoomChange("add_person", room)
	roomSend(author, roomScope("again", room))
	guest.awaitPersonRoomCopy(room, "again")
	again := oneWaits(t, guest.awaitWaiting(true))
	operatorEqual(t, "added again, the old tag stays in history", again.AddedAt != nil && again.Tags == 0, true)
	late := waitingRooms(guest.f.operatorFixture, seen)
	operatorEqual(t, "a late seen of the old membership clears nothing", oneWaits(t, late).AddedAt != nil, true)
}

// awaitWaiting waits until some room, or none, waits for guest's person.
func (guest instantSide) awaitWaiting(some bool) []protocol.RoomWaiting {
	guest.f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rooms := waitingRooms(guest.f.operatorFixture, nil)
		if len(rooms) > 0 == some {
			return rooms
		}
		if time.Now().After(deadline) {
			guest.f.t.Fatalf("waiting: %+v", rooms)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

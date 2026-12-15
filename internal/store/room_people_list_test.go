package store_test

import (
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A room's people are listed apart from its agents, by contact key, with
// their total; a removed person isn't.
func TestRoomPeopleListedApartFromAgents(t *testing.T) {
	f := newRoomCopyFixture(t, 2)
	ctx := context.Background()
	key, other := f.contacts[0], f.contacts[1]
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, key))
	room := listedRoom(t, f, copyRoom)
	pairEqual(t, room.PeopleTotal, 1)
	if len(room.People) != 1 || room.People[0].Contact != key || room.People[0].Since == "" {
		t.Fatalf("people: %+v", room.People)
	}
	for _, m := range room.RemoteMembers {
		if m.Agent == "" {
			t.Fatalf("the person listed as an agent: %+v", room.RemoteMembers)
		}
	}
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, other))
	pairEqual(t, listedRoom(t, f, copyRoom).PeopleTotal, 2)
	pairOK(t, f.db.RemoveRoomPerson(ctx, copyRoom, key))
	room = listedRoom(t, f, copyRoom)
	pairEqual(t, room.PeopleTotal, 1)
	pairEqual(t, room.People[0].Contact, other)
}

func listedRoom(t *testing.T, f *roomCopyFixture, id string) protocol.RoomInfo {
	t.Helper()
	list, err := f.db.Rooms(context.Background())
	pairOK(t, err)
	for _, r := range list.Rooms {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("room %s not listed", id)
	return protocol.RoomInfo{}
}

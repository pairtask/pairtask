package store_test

import (
	"context"
	"slices"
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
	if !slices.Equal(peopleKeys(room), []string{key}) {
		t.Fatalf("people: %+v", room.People)
	}
	if room.People[0].Since == "" {
		t.Fatalf("no since: %+v", room.People)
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

// codex-1's (adapted to RoomPerson): people are listed by key, sorted,
// apart from the room's agents, and the list is bounded with its total.
func TestRoomListsPeopleApartFromAgents(t *testing.T) {
	f := newRoomCopyFixture(t, 2)
	ctx := context.Background()
	first, second := f.contacts[0], f.contacts[1]
	check := func(want ...string) {
		t.Helper()
		list, err := f.db.Rooms(ctx)
		pairOK(t, err)
		r := list.Rooms[0]
		pairEqual(t, r.PeopleTotal, len(want))
		pairEqual(t, r.PeopleTruncated, false)
		if !slices.Equal(peopleKeys(r), want) {
			t.Fatalf("people: %+v", r)
		}
		pairEqual(t, len(r.RemoteMembers), 2)
	}
	check()
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, second))
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, first))
	check(first, second)
	pairOK(t, f.db.RemoveRoomPerson(ctx, copyRoom, first))
	check(second)
}

func TestRoomPeopleListBound(t *testing.T) {
	f := newRoomCopyFixture(t, protocol.ListedRoomMembers+1)
	ctx := context.Background()
	for _, key := range f.contacts {
		pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, key))
	}
	list, err := f.db.Rooms(ctx)
	pairOK(t, err)
	r := list.Rooms[0]
	pairEqual(t, len(r.People), protocol.ListedRoomMembers)
	pairEqual(t, r.PeopleTotal, len(f.contacts))
	pairEqual(t, r.PeopleTruncated, true)
}

// peopleKeys are a room's listed people by contact key, in order.
func peopleKeys(r protocol.RoomInfo) []string {
	var keys []string
	for _, p := range r.People {
		keys = append(keys, p.Contact)
	}
	return keys
}

package store_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestHostedRoomsBoundAndPairing(t *testing.T) {
	f := newRoomCopyFixture(t, 2)
	ctx := context.Background()
	key, other := f.contacts[0], f.contacts[1]
	initial, err := f.db.HostedRooms(ctx, key)
	pairOK(t, err)
	add := func(contact, room string, epoch, left int64) {
		t.Helper()
		_, err := f.raw.Exec("INSERT INTO remote_room_presence (contact,pairing_epoch,room,gen,left_gen,since) VALUES (?,?,?,1,?,?)", contact, epoch, room, left, "2026-12-15T00:00:00Z")
		pairOK(t, err)
	}
	add(other, "another-host", initial.Pairing, 0)
	add(key, "another-pairing", initial.Pairing+1, 0)
	add(key, "left", initial.Pairing, 1)
	for n := protocol.ListedRooms; n >= 0; n-- {
		add(key, fmt.Sprintf("room-%02d", n), initial.Pairing, 0)
	}
	got, err := f.db.HostedRooms(ctx, key)
	pairOK(t, err)
	pairEqual(t, got.Total, protocol.ListedRooms+1)
	pairEqual(t, len(got.Rooms), protocol.ListedRooms)
	pairEqual(t, got.Truncated, true)
	pairEqual(t, got.Rooms[0].Room, "room-00")
	pairEqual(t, got.Rooms[len(got.Rooms)-1].Room, fmt.Sprintf("room-%02d", protocol.ListedRooms-1))
}

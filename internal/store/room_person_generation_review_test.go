package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// A delayed first leave can arrive with a fresh sequence after the host
// removed and re-added the person. Only its membership number is old.
func TestRoomPersonLeaveCannotCancelANewerMembership(t *testing.T) {
	f := newRoomCopyFixture(t, 2)
	ctx := context.Background()
	key, other := f.contacts[0], f.contacts[1]
	for _, k := range f.contacts {
		pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, k))
		pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, k))
	}
	pairOK(t, f.db.RemoveRoomPerson(ctx, copyRoom, key))
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, key))
	leave := func(seq, gen uint64, want string) {
		t.Helper()
		n := messaging.RoomLeave{Room: copyRoom, Person: gen, Seq: seq, At: messageAt}
		reason, err := f.db.PeerMessages().ReceiveRoomLeave(ctx, key, n, messageAt)
		pairOK(t, err)
		pairEqual(t, reason, want)
	}
	leave(1, 1, messaging.RoomLeaveNotMember)
	pairEqual(t, f.memberRows(t, key, ""), 1)
	leave(2, 2, "")
	pairEqual(t, f.memberRows(t, key, ""), 0)
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, key))
	leave(2, 2, messaging.RoomLeaveStale)
	pairEqual(t, f.memberRows(t, key, ""), 1)
	pairEqual(t, f.memberRows(t, other, ""), 1)
	pairEqual(t, f.memberRows(t, key, "worker"), 1)
}

func TestRoomPersonDoesNotEnrolAnOlderPeer(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	key := f.contacts[0]
	_, err := f.raw.Exec("UPDATE peer_contacts SET peer_version=? WHERE identity_key=?", int(messaging.RoomLeaveVersion), key)
	pairOK(t, err)
	err = f.db.AddRoomPerson(context.Background(), copyRoom, key)
	if !errors.Is(err, store.ErrRoomPeopleUnsupported) {
		t.Fatalf("older peer: %v", err)
	}
	pairEqual(t, f.memberRows(t, key, ""), 0)
	pairEqual(t, f.memberRows(t, key, "worker"), 1)
}

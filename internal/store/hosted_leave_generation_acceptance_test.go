package store_test

import (
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/store"
)

func TestHostedLeaveChecksPairingAndGenerationIndependently(t *testing.T) {
	for _, tc := range []struct {
		name       string
		epochDelta int64
		gen        uint64
		stale      bool
	}{
		{"previous membership", 0, 8, true}, {"other pairing", 1, 9, true},
		{"generation alone stale", -1, 8, true}, {"pairing alone stale", 1, 0, true},
		{"current", 0, 9, false}, {"legacy", -1, 0, false}, {"generation only", -1, 9, false}, {"pairing only", 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRoomCopyFixture(t, 1)
			ctx, key := t.Context(), f.contacts[0]
			initial, err := f.db.HostedRooms(ctx, key)
			pairOK(t, err)
			pairEqual(t, initial.Pairing, int64(1))
			_, err = f.raw.Exec("INSERT INTO remote_room_presence (contact,pairing_epoch,room,gen,left_gen,since) VALUES (?,?,'studio',9,8,?)", key, initial.Pairing, "2026-12-15T00:00:00Z")
			pairOK(t, err)
			ask := store.RoomLeave{Contact: key, Room: "studio", Person: true, Epoch: initial.Pairing + tc.epochDelta, Gen: tc.gen}
			err = f.db.LeaveHostedRoom(ctx, ask, messageAt)
			if tc.stale {
				pairEqual(t, errors.Is(err, store.ErrNotInHostedRoom), true)
			} else {
				pairOK(t, err)
				pairEqual(t, errors.Is(f.db.LeaveHostedRoom(ctx, ask, messageAt), store.ErrNotInHostedRoom), true)
			}
			rooms, err := f.db.HostedRooms(ctx, key)
			pairOK(t, err)
			pending, err := f.db.PeerMessages().PendingRoomLeaves(ctx, key, 10)
			pairOK(t, err)
			if tc.stale {
				pairEqual(t, len(pending), 0)
				pairEqual(t, len(rooms.Rooms), 1)
				pairEqual(t, rooms.Rooms[0].Gen, uint64(9))
				return
			}
			pairEqual(t, len(rooms.Rooms), 0)
			pairEqual(t, len(pending), 1)
			pairEqual(t, pending[0].Person, uint64(9))
			pairEqual(t, pending[0].Seq, uint64(1))
		})
	}
}

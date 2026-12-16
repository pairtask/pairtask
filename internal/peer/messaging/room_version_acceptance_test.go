package messaging_test

import (
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// roomsOff is a store that doesn't keep rooms: its sessions stop at names.
type roomsOff struct{ *store.PeerMessages }

func (roomsOff) KeepsRooms() bool { return false }

// roomsOffIdentity also exchanges identity, which rides only over rooms.
type roomsOffIdentity struct{ roomsOff }

func (roomsOffIdentity) ExchangesIdentity() bool { return true }

// A store that doesn't keep rooms never offers RoomVersion (#622), with
// or without identity, so a room message can't reach it; with a store
// that does, both sides agree the version before rooms, either way round.
func TestRoomVersionNeedsAStoreThatKeepsRooms(t *testing.T) {
	presence := messaging.Presence{Kind: messaging.KindBroker, Readers: []string{}}
	off := func(t *testing.T, about string, identity bool) presenceSide {
		side := newPresenceSide(t, about, false, presence)
		bound := side.store.(*store.PeerMessages)
		side.store = roomsOff{bound}
		if identity {
			side.store = roomsOffIdentity{roomsOff{bound}}
		}
		return side
	}
	for _, c := range []struct {
		name           string
		dialer, server func(t *testing.T) presenceSide
		want           byte
	}{
		{"off-on", func(t *testing.T) presenceSide { return off(t, sessionContact, false) },
			func(t *testing.T) presenceSide { return newPresenceSide(t, presencePeer, false, presence) }, messaging.NameVersion},
		{"on-off", func(t *testing.T) presenceSide { return newPresenceSide(t, sessionContact, false, presence) },
			func(t *testing.T) presenceSide { return off(t, presencePeer, false) }, messaging.NameVersion},
		{"off-identity", func(t *testing.T) presenceSide { return off(t, sessionContact, true) },
			func(t *testing.T) presenceSide { return newPresenceSide(t, presencePeer, true, presence) }, messaging.NameVersion},
		{"on-on", func(t *testing.T) presenceSide { return newPresenceSide(t, sessionContact, false, presence) },
			func(t *testing.T) presenceSide { return newPresenceSide(t, presencePeer, false, presence) }, messaging.RoomMemberVersion},
	} {
		t.Run(c.name, func(t *testing.T) {
			if v := exchange(t, c.dialer(t), c.server(t)); v != c.want {
				t.Fatalf("agreed %d, want %d", v, c.want)
			}
		})
	}
}

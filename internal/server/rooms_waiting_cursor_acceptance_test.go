//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestWaitingRoomsStillReportsTagsAfterAnExcessiveCursor(t *testing.T) {
	f := roomFixture(t)
	author, _ := roomPeer(f, "alpha-one", protocol.Version)
	tagRoom(t, author, tagPost{"tag-before-seen", "alpha", protocol.OperatorID})
	first := oneWaits(t, waitingRooms(f, nil))

	roomOperator(f, map[string]any{"type": protocol.TypeOperatorRoom, "room_op": protocol.RoomOpSeen,
		"room": "alpha", "seq": first.Through + 100})

	tagRoom(t, author, tagPost{"tag-after-seen", "alpha", protocol.OperatorID})
	latest := oneWaits(t, waitingRooms(f, nil))
	if latest.Through <= first.Through {
		t.Fatalf("waiting cursor is %d, want the newer tag after %d", latest.Through, first.Through)
	}
}

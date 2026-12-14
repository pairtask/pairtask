package chat_test

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// New menu labels must not take over names accepted by /room NAME.
func TestRoomNamesRemainLiteralInSpaceTab(t *testing.T) {
	for _, name := range []string{"groups", "offer", "unoffer", "ask", "withdraw", "admit", "decline"} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSpaces(nil)
			h := spaceActionHarness(t, f)
			v2Command(h, "/room "+name)
			req := h.take(protocol.TypeOperatorRoom)
			chatEqual(t, "operation", req.RoomOp, protocol.RoomOpCreate)
			chatEqual(t, "room", req.Room, name)
			f.none(t)
		})
	}
}

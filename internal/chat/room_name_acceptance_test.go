package chat_test

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A room named like a /rooms word is opened by its exact name with
// /rooms open NAME, in any tab.
func TestRoomNamesRemainLiteralInSpaceTab(t *testing.T) {
	for _, name := range []string{"groups", "offer", "unoffer", "ask", "withdraw", "admit", "decline", "open", "leave", "post", "delete"} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSpaces(nil)
			h := spaceActionHarness(t, f)
			v2Command(h, "/rooms open "+name)
			req := h.take(protocol.TypeOperatorRoom)
			chatEqual(t, "operation", req.RoomOp, protocol.RoomOpCreate)
			chatEqual(t, "room", req.Room, name)
			f.none(t)
		})
	}
}

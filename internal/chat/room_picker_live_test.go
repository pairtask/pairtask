package chat_test

import (
	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

func TestRoomsPickAUserWithoutRetyping(t *testing.T) {
	h := commandCompleteHarness(t)
	v2Type(h, "leave this draft alone")
	commandCompleteLine(h, "rooms al")
	h.input(chatKey(tea.KeyTab, 0))
	chatEqual(t, "room selected", h.m.State().CommandLine.Text, "rooms alpha ")
	v2Type(h, "ad")
	h.input(chatKey(tea.KeyTab, 0))
	chatEqual(t, "action selected", h.m.State().CommandLine.Text, "rooms alpha add ")
	commandCompleteItems(t, h, []string{"@bob@here", "@carol@here"})
	chatEqual(t, "no add while navigating", h.m.State().InFlight, 0)
	h.input(chatKey(tea.KeyDown, 0))
	h.input(chatKey(tea.KeyEnter, 0))
	req := h.take(protocol.TypeOperatorRoom)
	chatEqual(t, "operation", req.RoomOp, protocol.RoomOpAdd)
	chatEqual(t, "room", req.Room, "alpha")
	chatEqual(t, "agent", req.AgentID, "carol")
	chatEqual(t, "draft", h.m.State().Draft, "leave this draft alone")
}

package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestSidebarSpaceHostDistinguishesOfflineFromUnknownPresence(t *testing.T) {
	const name = "unknown-presence-host"
	host := protocol.SpaceWorkspace{Workspace: "sha256:" + strings.Repeat("3", 64), Name: name}
	h := spaceChat(t, nil, []protocol.SpaceWorkspace{host}, nil)
	h.input(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.input(chatKey('b', tea.ModCtrl))
	// A host not seen is folded in the sidebar (§2); Go to says so.
	v3Contains(t, canvasGoTo(h), name+" Team · not seen") // the word /pair uses (#673)

	updateSpaceTab(h, "active", 2)
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{
		Type: protocol.TypeOperatorSpaceResult,
		SpaceResult: &protocol.SpaceResult{People: []protocol.SpacePerson{
			{Name: "Team", Role: "member", Workspaces: []protocol.SpaceWorkspace{spaceSelf, host}},
		}},
	})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	if list := canvasGoTo(h); strings.Contains(list, name+" Team · not seen") {
		t.Fatalf("Go to presents unknown presence as not seen: %q", list)
	}
}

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
	v3Contains(t, formattingRow(t, h, name), "not seen") // the word /pair uses (#673)

	updateSpaceTab(h, "active", 2)
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{
		Type: protocol.TypeOperatorSpaceResult,
		SpaceResult: &protocol.SpaceResult{People: []protocol.SpacePerson{
			{Name: "Team", Role: "member", Workspaces: []protocol.SpaceWorkspace{spaceSelf, host}},
		}},
	})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	if row := formattingRow(t, h, name); strings.Contains(row, "not seen") {
		t.Fatalf("the sidebar presents unknown presence as not seen: %q", row)
	}
}

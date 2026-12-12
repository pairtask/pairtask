package chat_test

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// #612: a pairing a space made, ended since, stays under that space in the
// nav, never under DIRECT PEERS, though the space no longer manages it.
func TestNavKeepsAnEndedSpacePairingUnderItsSpace(t *testing.T) {
	const name = "ended-space-mac"
	key := "sha256:" + strings.Repeat("6", 64)
	c := contactChatRow(key, name, true)
	if err := json.Unmarshal([]byte(`{"unpaired_at":"2026-12-12T05:12:48Z"}`), &c); err != nil {
		t.Fatal(err)
	}
	c.SpaceManaged, c.MadeBySpace = false, joinedSpaceID
	h := spaceChat(t, []protocol.PairingContactView{c}, []protocol.SpaceWorkspace{{Workspace: key, Name: name}}, nil)
	h.input(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.input(chatKey('b', tea.ModCtrl))
	sidebar := canvasSidebar(h)
	direct, spaces, found := strings.Cut(sidebar, "SPACES")
	if !found {
		t.Fatalf("no SPACES group:\n%s", sidebar)
	}
	if strings.Contains(direct, name) {
		t.Errorf("an ended space pairing is listed before SPACES, as a direct peer:\n%s", sidebar)
	}
	if !strings.Contains(spaces, name) {
		t.Errorf("the ended space pairing is missing under its space:\n%s", sidebar)
	}
}

package chat_test

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// #612: a pairing a space made, ended since, is one machine among the
// machines (the chat design, §2): folded with the ones not connected, and
// listed once in Go to.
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
	if strings.Contains(sidebar, name) || !strings.Contains(sidebar, "1 not connected") {
		t.Errorf("an ended pairing isn't folded with the machines not connected:\n%s", sidebar)
	}
	if n := strings.Count(canvasGoTo(h), name); n != 1 {
		t.Errorf("Go to lists the ended pairing %d times", n)
	}
}

package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Narrow, the top line counts what waits for your ack outside the open
// conversation, each message once (the chat design, §8): All already holds
// every room's and agent's, so All itself has nothing elsewhere.
func TestChatElsewhereCountsEachWaitingMessageOnce(t *testing.T) {
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 80, Height: 30})
	h.reply(h.take(protocol.TypeOperatorSnapshot), roomChatJSON(t, `{"type":"operator_snapshot","snapshot":{"watermark":{"epoch":"epoch","revision":1},"rooms":[{"id":"alpha","members":["author"]}],"rooms_total":1}}`))
	inbox, history := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	h.reply(inbox, chatInbox())
	direct := chatIncoming("direct-wait", 2) // from author, to you, asking for an ack
	h.reply(history, chatHistory(direct, roomChatScope(t, publicChatMessage("alpha-wait", 1), "alpha")))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	top := func() string { return strings.Split(ansi.Strip(h.m.View().Content), "\n")[0] }
	roomChatOpen(h, "alpha")
	v3Contains(t, top(), "!1 elsewhere") // in #alpha: the direct one
	goToOpen(h, "author")
	v3Contains(t, top(), "!1 elsewhere") // in author's: the room's
	goToOpen(h, "All")
	if strings.Contains(top(), "elsewhere") {
		t.Fatalf("All shows everything, yet says something waits elsewhere: %q", top())
	}
	v3Contains(t, top(), "Ctrl+G go to")
}

// goToOpen opens the place named, through Go to (§3).
func goToOpen(h *chatHarness, name string) {
	h.t.Helper()
	h.input(chatKey('g', tea.ModCtrl))
	v2Type(h, name)
	h.input(chatKey(tea.KeyEnter, 0))
}

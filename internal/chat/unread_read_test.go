package chat_test

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// TestChatScrollingUpThroughUnreadReadsIt: messages above the bottom
// window count as unread until the operator scrolls up to them.
func TestChatScrollingUpThroughUnreadReadsIt(t *testing.T) {
	h := unreadHarness(t, 80, 8, 12)
	if h.m.State().Unread == 0 {
		t.Fatal("a short window left nothing unread above it")
	}
	_ = h.m.View()                                      // the bottom window is drawn, as the app does after each update
	for i := 0; i < 60 && h.m.State().Unread > 0; i++ { // a short window pages two lines at a time
		h.input(chatKey(tea.KeyPgUp, 0))
		_ = h.m.View()
	}
	chatEqual(t, "scrolled through every message", h.m.State().Unread, 0)
}

// TestChatAcknowledgingReadsEvenWhatWasNotShown: a confirmed bulk
// acknowledgment clears unread, whether or not the lines were drawn.
func TestChatAcknowledgingReadsEvenWhatWasNotShown(t *testing.T) {
	h := unreadHarness(t, 19, 3, 3) // too small to draw: nothing is marked shown
	if h.m.State().Unread != 3 {
		t.Fatalf("setup: unread %d, want 3", h.m.State().Unread)
	}
	write := beginBulkAck(h, "/ack all")
	h.reply(write, bulkAckResponse(3, false, "m1", "m2", "m3"))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	chatEqual(t, "acknowledged messages are read", h.m.State().Unread, 0)
}

// unreadHarness is a chat of the given size whose inbox delivered n
// confirmed messages, m1…mN.
func unreadHarness(t *testing.T, width, height, n int) *chatHarness {
	t.Helper()
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: width, Height: height})
	inbox, history := h.baseline()
	h.reply(history, chatHistory())
	var msgs []protocol.Message
	var ids []string
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("m%d", i)
		msgs = append(msgs, chatIncoming(id, uint64(i)))
		ids = append(ids, id)
	}
	h.reply(inbox, chatInbox(msgs...))
	receipt := h.take(protocol.TypeOperatorReceived)
	h.reply(receipt, chatReceipt(ids...))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h
}

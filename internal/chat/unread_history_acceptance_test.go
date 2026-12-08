package chat_test

import (
	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

// Off-screen rows in the newest history page must not invent unread
// work from messages whose operator acknowledgment was already persisted.
func TestChatReviewAlreadyAcknowledgedHistoryDoesNotInventUnread(t *testing.T) {
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 19, Height: 3})
	inbox, history := h.baseline()
	h.reply(inbox, chatInbox())
	page := chatHistory(chatIncoming("done", 2), chatIncoming("pending", 1))
	page.History.Entries[0].OperatorStage = protocol.StageAgentAcknowledged
	h.reply(history, page)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	chatEqual(t, "only genuinely unread history counts", h.m.State().Unread, 1)
}

// A history (catch-up) of one's own outbound messages is not an unread
// message from an agent even when the terminal has not displayed them.
func TestChatReviewOwnSentHistoryDoesNotInventUnread(t *testing.T) {
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 19, Height: 3})
	inbox, history := h.baseline()
	h.reply(inbox, chatInbox())
	h.reply(history, chatSentHistory("mine", 1, 1, protocol.RecipientStage{AgentID: "author", Stage: protocol.StageAgentAcknowledged}))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	chatEqual(t, "own outgoing history is not unread", h.m.State().Unread, 0)
}

// A history page may show a message already present in the local unread
// timeline was acknowledged elsewhere, so the unread mark must clear.
func TestChatReviewHistoryAckClearsExistingUnread(t *testing.T) {
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 19, Height: 3})
	inbox, history := h.baseline()
	msg := chatIncoming("target", 1)
	h.reply(inbox, chatInbox(msg))
	receipt := h.take(protocol.TypeOperatorReceived)
	h.reply(receipt, chatReceipt("target"))
	h.await(func() bool { return h.m.State().Unread == 1 })
	page := chatHistory(msg)
	page.History.Entries[0].OperatorStage = protocol.StageAgentAcknowledged
	h.reply(history, page)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	chatEqual(t, "ack stage from history clears unread", h.m.State().Unread, 0)
}

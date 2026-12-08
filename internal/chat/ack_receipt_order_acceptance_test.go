package chat_test

import (
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

// The broker processed the receipt before acknowledging it in /ack all,
// but the earlier receipt reply can reach the chat model after the bulk ack.
func TestChatReviewLateReceiptCannotUndoConfirmedBulkAck(t *testing.T) {
	h := newChatHarness(t, chat.Bounds{})
	inbox, history := h.baseline()
	h.reply(history, chatHistory())
	h.reply(inbox, chatInbox(chatIncoming("target", 1)))
	receipt := h.take(protocol.TypeOperatorReceived)
	bulk := beginBulkAck(h, "/ack all")
	h.reply(bulk, bulkAckResponse(1, false, "target"))
	h.await(func() bool { return h.m.State().Entries[0].OperatorStage == protocol.StageAgentAcknowledged })
	h.reply(receipt, chatReceipt("target"))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	chatEqual(t, "older receipt must not downgrade acknowledged row", h.m.State().Entries[0].OperatorStage, protocol.StageAgentAcknowledged)
}

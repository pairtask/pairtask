package chat_test

import (
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

// A room can have zero pending rows while a sender is blocked by the
// global operator quota from pending rows in other conversations.
func TestChatReviewGlobalQuotaWarningSurvivesEmptyRoom(t *testing.T) {
	h := roomAckHarness(t, true)
	sixteen := 16
	h.wire.in <- protocol.Message{Type: protocol.TypeEvent, Event: &protocol.SessionEvent{
		Kind: protocol.EventInboxChanged, Pending: &sixteen, HeadSeq: 16,
		Watermark: protocol.Watermark{Epoch: "epoch", Revision: 2},
	}}
	status := h.take(protocol.TypeOperatorInboxStatus)
	drain := h.take(protocol.TypeOperatorReceive)
	h.reply(drain, chatInbox())
	usage := bulkUsage(16)
	usage.HeadSeq = 16
	usage.Rooms = []protocol.RoomUsage{{Room: "beta", Unacknowledged: 16, OldestUnacknowledgedSeq: 1}}
	h.reply(status, protocol.Message{Type: protocol.TypeOperatorInboxStatus, Inbox: &usage})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v3Contains(t, ansi.Strip(h.m.View().Content), "author 16/16 AT BOUND")
}

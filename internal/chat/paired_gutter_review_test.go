package chat_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPairedGutterReviewPrivateCopy(t *testing.T) {
	for _, width := range []int{60, 80, 120, 200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			row := ackContactRow(900, "needs_ack")
			row.Text = "firstXYZ" + strings.Repeat("x", width-10) + "\nlastXYZ"
			h := privateGutterHarness(t, width, row)
			before := ansi.Strip(h.m.View().Content)
			v3Contains(t, before, "Private 🔒")
			v3Contains(t, before, "#900")
			if got := copyAcrossWrappedRows(t, h, "firstXYZ", "lastXYZ"); got != row.Text {
				t.Errorf("before ack copied %q, want %q", got, row.Text)
			}
			v2Command(h, "/ack #900")
			req := h.take(protocol.TypeOperatorContact)
			row.AckState = "acked"
			ackContactReply(h, req, contactAckReply{count: 1, rows: []protocol.ContactMessageView{row}})
			if strings.Contains(ansi.Strip(h.m.View().Content), "▌") {
				t.Error("stale gutter")
			}
			if got := copyAcrossWrappedRows(t, h, "firstXYZ", "lastXYZ"); got != row.Text {
				t.Errorf("after ack copied %q, want %q", got, row.Text)
			}
		})
	}
}
func privateGutterHarness(t *testing.T, width int, row protocol.ContactMessageView) *chatHarness {
	t.Helper()
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: width, Height: 30})
	inbox, history := h.baseline()
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	key := "sha256:" + strings.Repeat("a", 64)
	contact := contactChatRow(key, "remote", true)
	contact.Acks = &protocol.ContactAckSummary{Unacked: 1, AckUpto: 900}
	msg := contactChatReply(contact)
	msg.PairingResult.AcksAvailable = true
	h.reply(pairingChatRequest(h, "list"), msg)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyTab, 0))
	page := contactMessagesPage(key, row)
	page.ContactPage.Acks = contact.Acks
	h.reply(h.take(protocol.TypeOperatorContact), page)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h
}

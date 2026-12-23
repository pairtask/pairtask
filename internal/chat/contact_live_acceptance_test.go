package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestContactLiveAcceptanceNonDialingContactUpdatesOnLinkEvents(t *testing.T) {
	key := "sha256:" + strings.Repeat("a", 64)
	h := contactChatHarness(t, contactChatRow(key, "Home Mac", true))
	h.input(chatKey(tea.KeyTab, 0))
	req := h.take(protocol.TypeOperatorContact)
	page := contactMessagesPage(key)
	page.ContactPage.Sync.Dials = false
	page.ContactPage.Sync.Live = false
	h.reply(req, page)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	// How messages leave is the top line's (the chat design, §4).
	top := func() string { return strings.Split(ansi.Strip(h.m.View().Content), "\n")[0] }
	v3Contains(t, top(), "messages leave at the next sync")
	for i, live := range []bool{true, false} {
		h.wire.in <- protocol.Message{Type: protocol.TypeEvent, Event: &protocol.SessionEvent{
			Kind: protocol.EventContactMessagesChanged, ContactKey: key, Watermark: protocol.Watermark{Epoch: "epoch", Revision: uint64(i + 2)},
		}}
		req = h.take(protocol.TypeOperatorContact)
		chatEqual(t, "link event refresh is read-only", req.ContactOp, protocol.ContactOpList)
		page = contactMessagesPage(key)
		page.ContactPage.Sync.Live = live
		h.reply(req, page)
		h.await(func() bool { return h.m.State().InFlight == 0 })
		if live {
			v3Contains(t, top(), "Home Mac   connected")
			v3Contains(t, contactInfo(h), "sent at once")
		} else {
			v3Contains(t, top(), "messages leave at the next sync")
			if strings.Contains(top(), "connected") {
				t.Fatal("closed link still shown as connected")
			}
		}
	}
}

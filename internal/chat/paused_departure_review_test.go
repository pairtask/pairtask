package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPausedContactReviewNoDeparturePromise(t *testing.T) {
	h, c := pauseChatHarness(t, true, true)
	h.input(tea.WindowSizeMsg{Width: 200, Height: 30})
	h.input(chatKey(tea.KeyEscape, 0))
	h.input(chatKey(tea.KeyTab, 0))
	page := contactMessagesPage(c.IdentityKey)
	page.ContactPage.Sync = protocol.ContactSyncView{Dials: true, LastFailure: "closed", Failures: 13}
	h.reply(h.take(protocol.TypeOperatorContact), page)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Type(h, "kept paused draft")
	view := ansi.Strip(h.m.View().Content)
	v3Contains(t, view, "paused by you")
	if strings.Contains(view, "sent at once") {
		t.Errorf("composer promises immediate delivery: %q", h.m.State().Hint)
	}
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "paused draft stays here", h.m.State().Draft, "kept paused draft")
	chatEqual(t, "no send", h.m.State().InFlight, 0)
}

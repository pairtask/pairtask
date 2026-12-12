package chat_test

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestSpaceHoldAndResumeAreVisibleInTheContact(t *testing.T) {
	h, c := pauseChatHarness(t, false, true)
	c.SpaceManaged, c.State, c.PausedReason = true, protocol.LinkPaused, "pairbook_unreachable"
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), contactChatReply(c))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	pauseChatOpen(t, h, c)

	view := strings.ToLower(strings.Join(screenLines(h), " "))
	for _, want := range []string{"paused", "pairbook", "/pair resume"} {
		v3Contains(t, view, want)
	}
}

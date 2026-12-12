package chat_test

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestContactResumeLeavesSpaceHoldVisible(t *testing.T) {
	h, c := pauseChatHarness(t, true, true)
	c.SpaceManaged, c.State, c.PausedReason = true, protocol.LinkPaused, "pairbook_unreachable"
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), contactChatReply(c))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	pauseChatOpen(t, h, c)

	v2Command(h, "/pair resume")
	req := h.take(protocol.TypeOperatorContact)
	chatEqual(t, "Resume lifts the operator's pause first", req.ContactOp, "resume")
	c.PausedAt = nil
	out := contactChatReply(c)
	out.Type, out.ContactOp, out.ContactKey = protocol.TypeOperatorContactResult, req.ContactOp, c.IdentityKey
	h.reply(req, out)
	h.await(func() bool { return h.m.State().InFlight == 0 })

	status := strings.ToLower(h.m.State().Status)
	v3Contains(t, status, "paused")
	v3Contains(t, status, "pairbook")
	if strings.Contains(status, "can flow") {
		t.Fatal("the status promised delivery while the automatic pause still applied")
	}
}

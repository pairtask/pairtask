package chat_test

import (
	"encoding/json"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// #608: /pair resume in the tab of a link its spaces hold paused asks the
// broker to read their maps again, not to lift an operator pause, and says
// how that went.
func TestSpacePausedResumeChatAcceptanceRetriesTheSpaces(t *testing.T) {
	for _, tc := range []struct {
		name    string
		retried []protocol.SpaceRetry
		want    string
	}{
		{"still unreachable", []protocol.SpaceRetry{{Space: "s1", Error: "lookup pairbook.example: no such host"}}, "still paused"},
		{"answered", []protocol.SpaceRetry{{Space: "s1", OK: true}}, "the Pairbook answered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, c := pauseChatHarness(t, false, true)
			c.State, c.PausedReason = protocol.LinkPaused, "pairbook_unreachable"
			v2Command(h, "/pair status")
			h.reply(pairingChatRequest(h, "status"), contactChatReply(c))
			h.await(func() bool { return h.m.State().InFlight == 0 })
			pauseChatOpen(t, h, c)
			v2Command(h, "/pair resume")
			req := h.take(protocol.TypeOperatorSpace)
			chatEqual(t, "op", req.SpaceRequest.Op, protocol.SpaceOpMapRetry)
			chatEqual(t, "contact", req.SpaceRequest.Contact, c.IdentityKey)
			out := protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{Retried: tc.retried}}
			h.reply(req, out)
			h.await(func() bool { return h.m.State().InFlight == 0 })
			v3Contains(t, h.m.State().Status, tc.want)
		})
	}
}

// The wire names agreed for #608.
func TestSpacePausedViewWireNames(t *testing.T) {
	raw, err := json.Marshal(protocol.SpaceResult{Retried: []protocol.SpaceRetry{{Space: "s", Error: "e"}}})
	if err != nil {
		t.Fatal(err)
	}
	chatEqual(t, "retried", string(raw), `{"retried":[{"space":"s","ok":false,"error":"e"}]}`)
}

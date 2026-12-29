package chat

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestGuestRoomShowsThatLocalCompletionStillAwaitsConfirmation(t *testing.T) {
	c := protocol.Claim{AgentID: "worker", Task: "audit", Role: protocol.RoleOwner, State: protocol.ClaimDone, Pending: true}
	view := protocol.ContactMessageView{Room: "engineering", MessageClaims: &protocol.MessageClaims{Claims: []protocol.Claim{c}}}
	line := plainBreaks.Replace(roomClaimWords(contactSides{ws: "host-mac"}, view))
	view.Claims[0].Pending = false
	confirmed := plainBreaks.Replace(roomClaimWords(contactSides{ws: "host-mac"}, view))
	if line == confirmed || !strings.Contains(line, "done") {
		t.Fatalf("locally completed pending claim reads %q; host-confirmed completion reads %q", line, confirmed)
	}
}

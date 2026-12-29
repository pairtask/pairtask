package chat

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestGuestRoomPendingReplyIsNotRenderedAsWon(t *testing.T) {
	claim := protocol.Claim{
		AgentID: "worker", Task: protocol.TaskReply, Role: protocol.RoleOwner,
		State: protocol.ClaimActive, Pending: true,
	}
	holder := protocol.Claim{
		AgentID: "host-worker", Task: protocol.TaskReply, Role: protocol.RoleOwner,
		State: protocol.ClaimActive, Remote: &protocol.ClaimRemote{Workspace: "host-key"},
	}
	for _, test := range []struct {
		name      string
		claims    []protocol.Claim
		incorrect string
	}{
		{"no known holder", []protocol.Claim{claim}, "worker took it"},
		{"known holder", []protocol.Claim{holder, claim}, "worker too"},
	} {
		t.Run(test.name, func(t *testing.T) {
			view := protocol.ContactMessageView{Room: "engineering", MessageClaims: &protocol.MessageClaims{Claims: test.claims}}
			line := plainBreaks.Replace(roomClaimWords(contactSides{ws: "host-mac"}, view))
			if strings.Contains(line, test.incorrect) || (!strings.Contains(line, "pending") && !strings.Contains(line, "waiting")) {
				t.Fatalf("unanswered guest claim reads as %q, want a pending status", line)
			}
		})
	}
}

func TestGuestRoomClaimsDistinguishLocalAgentFromHostNamedHere(t *testing.T) {
	c := protocol.PairingContactView{IdentityKey: homeKey, LocalName: "here"}
	confirmed := protocol.Claim{
		AgentID: "worker", Task: protocol.TaskReply, Role: protocol.RoleOwner,
		State: protocol.ClaimActive, Remote: &protocol.ClaimRemote{Workspace: c.IdentityKey},
	}
	second := confirmed
	second.Remote = nil
	second.Unconfirmed = true
	view := protocol.ContactMessageView{Room: "engineering", MessageClaims: &protocol.MessageClaims{Claims: []protocol.Claim{confirmed, second}}}
	m := New(Options{})
	m.pairing.snapshot = &protocol.PairingSnapshot{Contacts: []protocol.PairingContactView{c}}
	line := plainBreaks.Replace(strings.Join(m.contactClaimRows(sidesOf(c), view), "\n"))
	if strings.Contains(line, "worker@here took it") || !strings.Contains(line, "worker@here too") {
		t.Fatalf("room claim text does not distinguish the host from the local namesake: %q", line)
	}
}

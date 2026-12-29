package chat

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// "seen by" names a guest that only read the message, once, and an older
// answer never takes one away.
func TestSeenByNamesGuestsThatOnlyRead(t *testing.T) {
	m := New(Options{})
	m.pairing.snapshot = &protocol.PairingSnapshot{Contacts: []protocol.PairingContactView{{IdentityKey: homeKey, LocalName: "alex-mac"}}}
	e := &entry{direction: "sent", stages: map[string]stageState{}, msg: protocol.Message{MessageID: "post", Room: "docs"}}
	m.timeline.upsert(e)
	e.applyStage(protocol.RecipientStage{AgentID: "codex-1", Stage: protocol.StageAgentAcknowledged}, protocol.Watermark{Epoch: "e", Revision: 1})
	reader := protocol.RemoteReader{AgentID: "worker", Workspace: homeKey}
	m.timeline.keepRemoteSeen([]protocol.SentSummary{{MessageID: "post", RemoteSeen: []protocol.RemoteReader{reader}}})
	m.timeline.keepRemoteSeen([]protocol.SentSummary{{MessageID: "post"}})
	m.claims.byMessage = map[string]protocol.ClaimPage{"post": {Claims: []protocol.Claim{{Task: "audit", Role: protocol.RoleOwner, State: protocol.ClaimActive, AgentID: "worker", Remote: &protocol.ClaimRemote{Workspace: homeKey}}}}}
	const want = "seen by codex-1, worker@alex-mac · worker@alex-mac: audit"
	if got := plainBreaks.Replace(ansi.Strip(m.sentStatus(e))); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

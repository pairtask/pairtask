package chat

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// "seen by" names a guest that only read the message, once. An older answer
// changes nothing; a newer one without it, after an unpair, takes it out.
func TestSeenByNamesGuestsThatOnlyRead(t *testing.T) {
	m := New(Options{})
	m.pairing.snapshot = &protocol.PairingSnapshot{Contacts: []protocol.PairingContactView{{IdentityKey: homeKey, LocalName: "alex-mac", PairingEpoch: 3}}}
	e := &entry{direction: "sent", stages: map[string]stageState{}, msg: protocol.Message{MessageID: "post", Room: "docs"}}
	m.timeline.upsert(e)
	e.applyStage(protocol.RecipientStage{AgentID: "codex-1", Stage: protocol.StageAgentAcknowledged}, protocol.Watermark{Epoch: "e", Revision: 1})
	reader := protocol.RemoteReader{AgentID: "worker", Workspace: homeKey, PairingEpoch: 3}
	read := func(revision uint64, readers ...protocol.RemoteReader) {
		m.timeline.keepRemoteSeen([]protocol.SentSummary{{MessageID: "post", RemoteSeen: readers}}, protocol.Watermark{Epoch: "e", Revision: revision})
	}
	read(3, reader)
	read(2)
	m.claims.byMessage = map[string]protocol.ClaimPage{"post": {Claims: []protocol.Claim{{Task: "audit", Role: protocol.RoleOwner, State: protocol.ClaimActive, AgentID: "worker", Remote: &protocol.ClaimRemote{Workspace: homeKey}}}}}
	const want = "seen by codex-1, worker@alex-mac · worker@alex-mac: audit"
	if got := plainBreaks.Replace(ansi.Strip(m.sentStatus(e))); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	m.claims.byMessage = nil
	alone := func(when string) {
		t.Helper()
		if got := plainBreaks.Replace(ansi.Strip(m.sentStatus(e))); got != "seen by codex-1" {
			t.Errorf("%s: %q", when, got)
		}
	}
	m.pairing.snapshot.Contacts[0].PairingEpoch = 4
	alone("paired anew, the message not read again")
	m.pairing.snapshot.Contacts = nil
	alone("no longer a contact, the message not read again")
	read(4)
	alone("read again without it")
}

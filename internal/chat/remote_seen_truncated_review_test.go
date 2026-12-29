package chat

import (
	"fmt"
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRemoteSeenShowsReaderFromFreshSnapshotWithTruncatedContacts(t *testing.T) {
	m := New(Options{})
	contacts := make([]protocol.PairingContactView, protocol.ListedPairingContacts)
	for i := range contacts {
		contacts[i] = protocol.PairingContactView{
			IdentityKey:  fmt.Sprintf("sha256:%064x", i),
			PairingEpoch: 1,
		}
	}
	m.pairing.snapshot = &protocol.PairingSnapshot{
		Contacts: contacts, ContactsTruncated: true, ContactsTotal: len(contacts) + 1,
	}
	e := &entry{direction: "sent", msg: protocol.Message{MessageID: "post", Room: "docs"}}
	m.timeline.upsert(e)
	reader := protocol.RemoteReader{AgentID: "worker", Workspace: homeKey, PairingEpoch: 3}
	m.timeline.keepRemoteSeen([]protocol.SentSummary{
		{MessageID: "post", RemoteSeen: []protocol.RemoteReader{reader}},
	}, protocol.Watermark{Epoch: "e", Revision: 7})
	if got := m.seenState(e).seen; !slices.Contains(got, m.guestName(reader.AgentID, reader.Workspace)) {
		t.Fatalf("fresh broker snapshot identified a current reader, but the transcript suppressed it: %v", got)
	}
}

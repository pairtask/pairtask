package store_test

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestRemoteSeenStoreDropsUnpairedReader(t *testing.T) {
	f := newRoomCopyFixture(t, 2)
	const id = "seen-post"
	ctx := t.Context()
	pairOK(t, operatorRoomPost(t, f.db, id))
	f.drain(t)
	for _, contact := range f.contacts {
		pairOK(t, f.db.PeerMessages().PeerAgentRead(ctx, contact, messaging.AgentRead{ID: id, Agent: "worker"}, messageAt))
	}
	read := func(want ...string) {
		t.Helper()
		sent, err := f.db.RecentOperatorSent(ctx, store.SentQuery{Limit: 16, StageLimit: 8})
		pairOK(t, err)
		pairEqual(t, len(sent), 1)
		page, err := f.db.ReadOperatorHistory(ctx, store.HistoryQuery{
			Page: protocol.PageRequest{Limit: 1}, Budget: 65536,
		})
		pairOK(t, err)
		pairEqual(t, len(page.Entries), 1)
		for _, readers := range [][]protocol.RemoteReader{sent[0].RemoteSeen, page.Entries[0].RemoteSeen} {
			pairEqual(t, len(readers), len(want))
			for _, r := range readers {
				if r.AgentID != "worker" || !slices.Contains(want, r.Workspace) {
					t.Fatalf("unexpected reader %+v", r)
				}
			}
		}
	}
	read(f.contacts...)
	gone := &operatorContactFixture{db: f.db, raw: f.raw, contact: f.contacts[0]}
	_, _, err := f.db.UnpairContact(ctx, unpairRequest(t, gone, "retire-reader"))
	pairOK(t, err)
	read(f.contacts[1])
}

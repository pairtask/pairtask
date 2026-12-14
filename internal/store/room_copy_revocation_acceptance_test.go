package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// A room copy may wait for a drain while the other workspace changes
// what it shares. Only the intersection with the original audience goes.
func TestRoomCopiesRecheckRemoteAudience(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx := context.Background()
	key := f.contacts[0]
	directory := func(ids ...string) {
		t.Helper()
		pairOK(t, f.db.PeerMessages().SetPeerDirectory(ctx, key, ids, messageAt))
	}
	directory("stay", "worker")
	add := func(id string) {
		t.Helper()
		pairOK(t, f.db.JoinRemoteRoom(ctx, store.RemoteRoomMember{Room: copyRoom, Contact: key, Agent: id}))
	}
	add("stay")
	msg := protocol.Message{Type: protocol.TypeMsg, MessageID: "staged", Seq: 1, TS: &messageAt, From: "sender", To: protocol.Broadcast, Room: copyRoom, Origin: protocol.OriginAgent, Payload: []byte(`{"text":"staged post"}`), Durable: true, AckRequested: true}
	_, err := f.db.PersistPublicBroadcast(ctx, msg, nil)
	pairOK(t, err)
	pairEqual(t, f.staged(t, key), 1)
	directory("late", "stay")
	add("late")
	d := f.drain(t)
	pairEqual(t, len(d.Queued), 1)
	rows, _, err := f.db.PeerMessages().Page(ctx, key, 0, 10)
	pairOK(t, err)
	if len(rows) != 1 || !slices.Equal(rows[0].Message.To, []string{"stay"}) {
		t.Fatalf("queued %+v", rows)
	}
}

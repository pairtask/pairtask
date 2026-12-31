package store_test

import (
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestWaitingKindsTellsDirectMessagesFromRoomPosts(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, messages, key := context.Background(), f.db.PeerMessages(), f.contacts[0]
	want := func(all, direct int) {
		t.Helper()
		a, d, err := messages.WaitingKinds(ctx, key)
		pairOK(t, err)
		pairEqual(t, [2]int{a, d}, [2]int{all, direct})
	}
	want(0, 0)

	pairOK(t, f.db.JoinRemoteRoom(ctx, store.RemoteRoomMember{Room: copyRoom, Contact: key, Agent: "worker"}))
	post := protocol.Message{Type: protocol.TypeMsg, MessageID: "post", Seq: 1, TS: &messageAt, From: "sender", To: protocol.Broadcast, Room: copyRoom,
		Origin: protocol.OriginAgent, Payload: []byte(`{"text":"to the room"}`), Durable: true, AckRequested: true}
	_, err := f.db.PersistPublicBroadcast(ctx, post, nil)
	pairOK(t, err)
	pairEqual(t, len(f.drain(t).Queued), 1)
	want(1, 0)

	_, err = messages.Queue(ctx, messaging.Outgoing{Contact: key, ID: "direct", Text: "to you", Now: messageAt})
	pairOK(t, err)
	want(2, 1)
	pairOK(t, messages.Delivered(ctx, key, "direct", messageAt))
	want(1, 0)
}

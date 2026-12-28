package store_test

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestPeerRoomUnsignedPostRemainsReadableWithoutAttention(t *testing.T) {
	ctx := t.Context()
	f := newRoomCopyFixture(t, 1)
	key := f.contacts[0]
	post := messaging.Message{N: 1, ID: "unsigned-guest-room-post", Room: copyRoom,
		From: "worker", Text: "Here is the draft", Person: &messaging.RoomPerson{Tagged: true}}
	answer, err := f.db.PeerMessages().AcceptVersion(ctx, key, messaging.Arrival{
		Version: int(messaging.RoomTagVersion), Message: post, At: messageAt,
	})
	pairOK(t, err)
	if !answer.Stored {
		t.Fatalf("room post was refused under the ordinary optional-seal policy: %+v", answer)
	}

	pending, err := f.db.PendingImports(ctx, 10)
	pairOK(t, err)
	pairEqual(t, len(pending), 1)
	result, err := f.db.ImportRemote(ctx, pending[0], 1, messageAt)
	pairOK(t, err)
	pairEqual(t, result.State, store.ImportImported)
	pairEqual(t, result.Msg.Room, copyRoom)
	pairEqual(t, result.Msg.Origin, protocol.OriginRemote)
	pairEqual(t, slices.ContainsFunc(result.Recipients, func(r protocol.Recipient) bool { return r.AgentID == protocol.OperatorID }), true)
	pairEqual(t, len(result.Msg.Mentions), 0)
	pairEqual(t, len(result.Assigned), 0)
	pairEqual(t, f.count(t, `SELECT COUNT(*) FROM durable_inbox WHERE message_id = ? AND agent_id = ?`, result.Msg.MessageID, protocol.OperatorID), 1)
}

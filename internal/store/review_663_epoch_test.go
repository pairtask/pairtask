package store_test

import (
	"context"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"testing"
)

func TestReview663PairingBoundary(t *testing.T) {
	f := namespaceFixture(t)
	ctx := context.Background()
	pm := f.db.PeerMessages()
	old, err := pm.Admit(ctx, f.key)
	pairOK(t, err)
	initial := messaging.RoomMember{Room: "studio", Rev: 7, Person: 1, Agents: []string{"recipient"}, At: messageAt}
	_, err = old.ReceiveRoomMember(ctx, f.key, initial, messageAt)
	pairOK(t, err)
	_, err = f.db.CreateRoom(ctx, "previous")
	pairOK(t, err)
	_, err = f.raw.Exec("INSERT INTO room_remote_members(room_id,contact,agent_id,pairing_epoch,joined_at) SELECT 'previous',identity_key,'worker',pairing_epoch,'2026-01-01T00:00:00Z' FROM peer_contacts WHERE identity_key=?", f.key)
	pairOK(t, err)
	sent, err := old.PendingRoomMembers(ctx, f.key, 10)
	pairOK(t, err)
	pairEqual(t, len(sent), 1)
	namespaceRepair(t, f)
	initial.Rev++
	if _, err = old.ReceiveRoomMember(ctx, f.key, initial, messageAt); err == nil {
		t.Fatal("old session still writes")
	}
	next, err := pm.PendingRoomMembers(ctx, f.key, 10)
	pairOK(t, err)
	pairEqual(t, len(next), 0)
	rooms, err := f.db.AgentHostedRooms(ctx, "recipient")
	pairOK(t, err)
	pairEqual(t, len(rooms), 0)
	person, err := f.db.HostedRooms(ctx, f.key)
	pairOK(t, err)
	pairEqual(t, len(person.Rooms), 0)
	initial.Rev = 1
	_, err = pm.ReceiveRoomMember(ctx, f.key, initial, messageAt)
	pairOK(t, err)
	rooms, err = f.db.AgentHostedRooms(ctx, "recipient")
	pairOK(t, err)
	pairEqual(t, len(rooms), 1)
}

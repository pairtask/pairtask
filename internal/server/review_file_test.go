//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

// A guest agent's post in a room here is signed by its own broker. The
// room's members here must read that signature as good: it names this
// workspace and this room, not each member.
func TestReviewGuestPostWithFileReferences(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	first := &sessionProbe{operatorPeer: sides[1].f.peer("first", protocol.Version)}
	watcher := mcpAgent(t, sides[0].f.agent, "watcher")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "first")
	roomCommand(host.f.operatorFixture, "add", "watcher", room)
	first.send(map[string]any{
		"type": "msg", "message_id": "guest-post", "workspace": guest.key,
		"room": room, "durable": true, "ack_requested": true,
		"files":   filesServerSample(),
		"payload": map[string]string{"text": "guest progress"},
	})
	operatorEqual(t, "guest post accepted", first.frame().text("stage"), "accepted")
	local.read()
	got := mcpMessage(t, watcher)
	operatorEqual(t, "the post", got.Room+" "+got.From, room+" first")
	if got.Seal == "" {
		t.Fatal("the guest's post reached the member without its seal")
	}
	if got.Verification == nil || got.Verification.State != signing.Verified {
		t.Fatalf("the member reads the guest's signature as %+v", got.Verification)
	}
}

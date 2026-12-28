//go:build linux

package server

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func TestPeerRoomTagPreservesGuestPostVerification(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	host, guest, _ := remoteRoomPairFrom(t, sides, room, "worker")
	reader := mcpAgent(t, host.f.agent, "reader")
	roomChange(host.f.operatorFixture, "add", "reader", room)

	mcpTool(t, worker, "send", map[string]any{
		"workspace": guest.key, "room": room, "message_id": "verified-guest-tag",
		"text": "Please look", "mentions": []string{protocol.OperatorID},
	})
	got := mcpMessage(t, reader)
	if got.Remote == nil || got.Remote.MessageID != "verified-guest-tag" {
		t.Fatalf("expected the tagged guest post, got: %+v", got)
	}
	operatorEqual(t, "delivered with the explicit tag", slices.Contains(got.Mentions, protocol.OperatorID), true)
	operatorEqual(t, "delivered to the host room", got.Room, room)
	if got.Verification == nil || got.Verification.State != signing.Verified {
		t.Fatalf("valid tagged guest post lost verification: %+v", got.Verification)
	}
}

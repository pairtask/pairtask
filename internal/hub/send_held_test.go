package hub

import (
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// An agent's send to a paired workspace's operator (#511): once that
// workspace's inbox has turned a message away, the accepted stage of the
// agent's next send says so, and the workspaces list does too. Nothing is
// refused: every message stays queued.
func TestAnAgentsSendIsToldWhenTheirInboxHoldsEarlierMessages(t *testing.T) {
	h, contact := remoteHubFixture(t)
	agent := remoteHubClient(t, h, "sender", 13)
	remoteHubShare(t, h, contact, agent.ID)
	first := sendToOperator(t, heldSend{h, agent, contact}, "before-it-filled")
	if first.ContactHeld != nil {
		t.Fatalf("a send to an inbox with room says held: %+v", first)
	}
	// Their inbox turns the first message away as full, as a session records it.
	ctx := context.Background()
	messageWorkerOK(t, h.store.PeerMessages().Refused(ctx, contact, messaging.Refused{ID: "before-it-filled", Refusal: messaging.Refuse(messaging.ReasonInboxFull)}))

	second := sendToOperator(t, heldSend{h, agent, contact}, "while-it-is-full")
	assertHeldOne(t, second.ContactHeld)
	listed, err := h.heldBy(ctx, contact)
	messageWorkerOK(t, err)
	assertHeldOne(t, listed) // what the workspaces list carries
	// Both messages are still queued: a hold loses nothing.
	rows, err := h.store.PeerMessages().Offer(ctx, contact, h.pair.cfg.Clock(), messaging.SessionLimit)
	messageWorkerOK(t, err)
	messageSyncEqual(t, len(rows), 2)
}

// heldSend is an agent sending to a paired workspace through the hub.
type heldSend struct {
	h       *Hub
	agent   *Client
	contact string
}

// sendToOperator sends id to the workspace's operator and answers the
// accepted stage the agent gets.
func sendToOperator(t *testing.T, s heldSend, id string) protocol.Message {
	t.Helper()
	msg := workspaceMessage(s.contact, id)
	msg.To = protocol.OperatorID
	out := workspaceRouteResult(t, s.h, s.agent, msg)
	messageSyncEqual(t, out.Stage, protocol.StageAccepted)
	return out
}

// assertHeldOne: held says their full inbox holds one message.
func assertHeldOne(t *testing.T, held *protocol.HeldView) {
	t.Helper()
	if held == nil {
		t.Fatal("nothing says their inbox holds a message")
	}
	messageSyncEqual(t, held.Reason, protocol.HeldInboxFull)
	messageSyncEqual(t, held.Queued, 1)
	messageSyncEqual(t, held.Since.IsZero(), false)
}

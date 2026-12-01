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
	send := func(id string) protocol.Message {
		msg := workspaceMessage(contact, id)
		msg.To = protocol.OperatorID
		return workspaceRouteResult(t, h, agent, msg)
	}
	first := send("before-it-filled")
	if first.Stage != protocol.StageAccepted || first.ContactHeld != nil {
		t.Fatalf("a send to an inbox with room: %+v", first)
	}
	// Their inbox turns the first message away as full, as a session records it.
	ctx := context.Background()
	messageWorkerOK(t, h.store.PeerMessages().Refused(ctx, contact, messaging.Refused{ID: "before-it-filled", Refusal: messaging.Refuse(messaging.ReasonInboxFull)}))

	second := send("while-it-is-full")
	if second.Stage != protocol.StageAccepted {
		t.Fatalf("the second send wasn't queued: %+v", second)
	}
	held := second.ContactHeld
	if held == nil || held.Reason != protocol.HeldInboxFull || held.Queued != 1 || held.Since.IsZero() {
		t.Fatalf("the accepted stage doesn't say their inbox holds a message: %+v", second)
	}
	views, err := h.heldBy(ctx, contact)
	messageWorkerOK(t, err)
	if views == nil || views.Queued != 1 {
		t.Fatalf("workspaces would list no hold: %+v", views)
	}
	// Both messages are still queued: a hold loses nothing.
	rows, err := h.store.PeerMessages().Offer(ctx, contact, h.pair.cfg.Clock(), messaging.SessionLimit)
	messageWorkerOK(t, err)
	if len(rows) != 2 {
		t.Fatalf("queued for the next session: %d, want 2", len(rows))
	}
}

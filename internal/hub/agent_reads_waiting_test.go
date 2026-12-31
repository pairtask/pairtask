package hub

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// A pending acknowledgment survives a downgrade. It asks for a round only
// on a version that can send it. Ordinary receipts still ask on either.
func TestAgentReadsWaitForRouting(t *testing.T) {
	ctx := context.Background()
	h := newRetryFixture(t).h
	h.SetPairing(PairingConfig{Clock: time.Now, Dial: func(context.Context, string) (net.Conn, error) {
		t.Fatal("unexpected dial")
		return nil, context.Canceled
	}})
	key := remoteHubContact(t, h, 1)
	a := remoteHubClient(t, h, "reader", 12)
	parent := remoteHubImported(t, h, key, a)
	s := h.store.PeerMessages()
	messageWorkerOK(t, s.QueueAgentRead(ctx, parent.MessageID, a.ID, time.Now()))
	bound, err := s.Admit(ctx, key)
	messageWorkerOK(t, err)
	d := h.door(key)
	more := func(v byte) bool {
		l, ok := h.claimLive(key, true)
		messageSyncEqual(t, ok, true)
		defer h.releaseLive(key, l)
		return h.link(nil, l, FirstRound{Store: bound, Version: v}).More()
	}

	messageSyncEqual(t, d.mayKnock(ctx), true) // version still unknown
	messageSyncEqual(t, more(messaging.LiveVersion), false)
	messageWorkerOK(t, bound.SawVersion(ctx, messaging.LiveVersion))
	messageSyncEqual(t, d.mayKnock(ctx), false)
	messageSyncEqual(t, more(messaging.RoutingVersion), true)
	reads, err := s.PendingAgentReads(ctx, key, 1)
	messageWorkerOK(t, err)
	messageSyncEqual(t, len(reads), 1)
	messageWorkerOK(t, bound.SawVersion(ctx, messaging.RoutingVersion))
	messageSyncEqual(t, d.mayKnock(ctx), true)

	messageWorkerOK(t, bound.SawVersion(ctx, messaging.LiveVersion))
	remoteHubStage(t, h, key, messaging.Message{ID: "operator", N: 2})
	n, err := s.MarkRead(ctx, key, []string{"operator"}, time.Now())
	messageWorkerOK(t, err)
	messageSyncEqual(t, n, 1)
	messageSyncEqual(t, d.mayKnock(ctx), true)
	messageSyncEqual(t, more(messaging.LiveVersion), true)
}

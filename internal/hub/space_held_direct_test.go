package hub

import (
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

func TestSpaceReconcileSkipsHeldDirectEvenWithRetainedAttempt(t *testing.T) {
	ctx := context.Background()
	h, key := remoteHubFixture(t)
	_, _, err := h.store.SpaceAttempt(ctx, key, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", [16]byte{1})
	messageWorkerOK(t, err)
	skip, err := h.skipDial(ctx, key)
	messageWorkerOK(t, err)
	messageSyncEqual(t, skip, true)
	// A normal notice that the other side ended its direct pairing does
	// not grant the space ownership over the local direct pairing.
	c, err := h.store.PeerMessages().AdmitControl(ctx, key)
	messageWorkerOK(t, err)
	_, err = c.AcceptNotice(ctx, messaging.ContactState{Gen: 5, State: messaging.ContactStateUnpaired})
	messageWorkerOK(t, err)
	ended, err := h.store.EndedByPeer(ctx, key)
	messageWorkerOK(t, err)
	messageSyncEqual(t, ended, true)
	skip, err = h.skipDial(ctx, key)
	messageWorkerOK(t, err)
	messageSyncEqual(t, skip, true)
}

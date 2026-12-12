package hub

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/pairbook"
)

func TestSpaceRecoveryClearsRemotePauseAtTheSameEpoch(t *testing.T) {
	f := newRouteFixture(t, routeCase{})
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	f.ctx = ctx
	previous, _, found, err := f.local.store.SpaceMap(f.ctx, hubSpaceID)
	messageWorkerOK(t, err)
	messageSyncEqual(t, found, true)
	directoryNow := time.UnixMilli(previous.SpaceMap.ExpiresAt)
	f.local.SetSpaceTiming(SpaceTiming{Now: func() time.Time { return directoryNow }, After: realSpaceTiming().After})
	now := time.Now()
	noticeClock := func() time.Time { return now }
	f.local.SetPairing(PairingConfig{Clock: noticeClock})
	f.remote.SetPairing(PairingConfig{Clock: noticeClock, Dial: f.dialSpaceHeldPeer})

	c := f.readPeerHold(t)
	messageSyncEqual(t, c.PeerState, protocol.LinkPaused)
	messageSyncEqual(t, c.State, protocol.LinkPaused)

	next := previous.SpaceMap
	next.Version++
	next.IssuedAt, next.ExpiresAt = directoryNow.UnixMilli(), directoryNow.Add(time.Hour).UnixMilli()
	messageWorkerOK(t, f.local.KeepSpaceMap(f.ctx, hubSpaceID, pairbook.SignSpaceMap(hubSpaceKey("retire owner"), next)))
	now = now.Add(messageBackoffMin + time.Second)
	recovered := f.readPeerHold(t)
	messageSyncEqual(t, recovered.PeerState, "")
	messageSyncEqual(t, recovered.State, protocol.LinkConnected)
	messageSyncEqual(t, recovered.PairingEpoch, c.PairingEpoch)
}

func (f *routeFixture) readPeerHold(t *testing.T) protocol.PairingContactView {
	t.Helper()
	c, found, err := f.remote.store.Contact(f.ctx, f.localKey)
	messageWorkerOK(t, err)
	if !found || c.Destination == "" {
		t.Fatal("the current workspace has no route to the held workspace")
	}
	_, err = f.remote.dialControl(f.ctx, c, []string{c.Destination})
	messageWorkerOK(t, err)
	got := addressAwait(t, f.result)
	messageWorkerOK(t, got.err)
	if !got.result.Sent {
		t.Fatal("the workspace did not send its current state over the control session")
	}
	snapshot, err := f.remote.pairingSnapshot(f.ctx)
	messageWorkerOK(t, err)
	return findRouteContact(t, snapshot.Contacts, f.localKey)
}

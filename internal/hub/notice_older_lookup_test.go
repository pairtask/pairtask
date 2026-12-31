package hub

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// heldDirectory answers the first lookup once released, and no other.
type heldDirectory struct {
	space.MapDirectory
	calls            atomic.Int32
	started, release chan struct{}
}

func (d *heldDirectory) MapAddress(ctx context.Context, _ space.Pin, _ ed25519.PublicKey) (pairbook.SignedAddress, error) {
	if d.calls.Add(1) > 1 {
		return pairbook.SignedAddress{}, errors.New("route lookup could not complete")
	}
	close(d.started)
	select {
	case <-d.release:
		return pairbook.SignedAddress{Address: pairbook.Address{Addrs: []string{liveRoute}}}, nil
	case <-ctx.Done():
		return pairbook.SignedAddress{}, ctx.Err()
	}
}

// A job that read the pause before the unpair resumes while the unpair's own
// lookup runs: it must neither look up again nor take the unpair's place.
func TestAnOlderNoticeLeavesTheRunningLookupAlone(t *testing.T) {
	f := newRouteFixture(t, routeCase{addresses: []string{liveRoute}})
	d := &heldDirectory{started: make(chan struct{}), release: make(chan struct{})}
	f.local.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return d, nil }})
	var pauses atomic.Int32
	f.local.SetSpaceTiming(SpaceTiming{Now: time.Now, After: func(time.Duration, func()) func() bool {
		pauses.Add(1)
		return func() bool { return true }
	}})
	hubPauseContact(t, f.local, f.remoteKey, true)
	old, err := f.local.store.PeerMessages().PendingNotices(f.ctx, time.Now())
	messageWorkerOK(t, err)
	messageSyncEqual(t, len(old), 1)
	unpair := f.unpair()
	messageSyncEqual(t, old[0].Gen < unpair.Gen, true)

	done := make(chan struct{})
	go func() { defer close(done); f.local.deliverDueNotice(f.ctx, f.remoteKey) }()
	select {
	case <-d.started:
	case <-f.ctx.Done():
		t.Fatal("the unpair's lookup never started")
	}
	f.local.deliverNotice(f.ctx, old[0])
	close(d.release)
	<-done

	messageSyncEqual(t, d.calls.Load(), int32(1))
	messageSyncEqual(t, pauses.Load(), int32(0))
	messageSyncEqual(t, len(f.dialed), 1)
	f.requireDelivered(unpair)
}

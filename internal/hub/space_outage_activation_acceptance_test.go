package hub

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/pairbook"
)

func TestSpaceManagedPairingSurvivesBetweenMapKeepAndActivation(t *testing.T) {
	f := newSpaceOutageFixture(t)
	f.now = time.UnixMilli(f.mapBefore.ExpiresAt)
	f.lapse()

	// Hold the refresh at the point where it has durably kept the verified
	// map but has yet to take contactsMu to install it as active authority.
	next := f.mapBefore.SpaceMap
	next.Version++
	next.IssuedAt, next.ExpiresAt = f.now.UnixMilli(), f.now.Add(time.Hour).UnixMilli()
	m := pairbook.SignSpaceMap(hubSpaceKey("retire owner"), next)
	_, err := f.hub.store.KeepSpaceMap(f.ctx, m.Space, m, f.now)
	messageWorkerOK(t, err)
	if _, ok := f.hub.SpaceAuthority(m.Space); ok {
		t.Fatal("fixture unexpectedly activated the newly kept map")
	}

	f.reconcile(t, f.hub, f.epoch)
}

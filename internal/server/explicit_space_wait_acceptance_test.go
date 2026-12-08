//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Explicitly unpairing a space-made contact is deliberate detach, not a
// transient connection failure. It stays detached until the operator
// explicitly chooses the still-granted space route.
func TestSpaceMadeExplicitUnpairWaitsForUseSpace(t *testing.T) {
	p := newAutoPair(t)
	n, other := p.low, p.high
	before := topologyContact(t, n, other)
	if !before.SpaceManaged || !before.Confirmed {
		t.Fatal("fixture did not establish a space-owned pairing")
	}
	contactChange(t, n, other, protocol.ContactOpUnpair)
	// The production scheduler retries after at least five seconds: wait
	// through a real retry opportunity, not only the immediate mutation.
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if epoch := spaceContactEpoch(t, n, other); epoch != 0 {
			t.Fatalf("space silently reconnected after explicit detach: epoch %d", epoch)
		}
		time.Sleep(50 * time.Millisecond)
	}
	detached := topologyContact(t, n, other)
	operatorEqual(t, "explicit detach status", routeField(t, detached, "state"), "unpaired")
	if detached.UnpairedAt == nil || detached.Confirmed {
		t.Fatalf("not detached: %+v", detached)
	}
	// The still-valid grant is visible as an option, not a connection.
	assertSingleGrantedRoute(t, detached)
	applied := useSpaceRoute(t, n, other, routeChoice{detached.PairingEpoch, autoSpaceID, "connect-on-purpose"})
	operatorEqual(t, "explicit connect accepted", applied.text("type"), protocol.TypeOperatorContactResult)
	awaitSpaceReconnect(t, n, other, before.PairingEpoch)
	remoteReplyRoundTrip(t, []instantSide{{n.redeemOperatorFixture, other.key}, {other.redeemOperatorFixture, n.key}})
}

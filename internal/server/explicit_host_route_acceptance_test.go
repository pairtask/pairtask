//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/hub"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A high-key workspace whose address is no longer published is the side
// that dials the low-key host. Connect must follow the current route rule,
// not return merely as an instruction for the other machine to dial.
func TestExplicitSpaceConnectHigherKeyNonHost(t *testing.T) {
	p := newAutoPair(t)
	high, low := p.high, p.low
	before := topologyContact(t, high, low)
	p.directory.mu.Lock()
	p.directory.strictNotFound = true // the Pairbook's own answer: high publishes no address
	delete(p.directory.addresses, high.key)
	p.directory.mu.Unlock()
	contactChange(t, high, low, protocol.ContactOpUnpair)
	// If a session is still busy, the notice stays due until the next
	// worker pass. Forcing a reverse sync can consume the control slot
	// before that pass. Wait for the host to observe the real detach.
	host := waitForRemoteDetach(t, low, high, hub.MessageActiveInterval+10*time.Second)
	operatorEqual(t, "host received detach notice", host.PeerState, "unpaired")
	detached := topologyContact(t, high, low)
	applied := useSpaceRoute(t, high, low, routeChoice{detached.PairingEpoch, autoSpaceID, "connect-non-host"})
	operatorEqual(t, "explicit Connect accepted", applied.text("type"), protocol.TypeOperatorContactResult)
	if got := spaceContactEpoch(t, high, low); got <= before.PairingEpoch {
		t.Fatalf("Connect returned before the actual dialing side confirmed a fresh epoch: local %d, before %d", got, before.PairingEpoch)
	}
}

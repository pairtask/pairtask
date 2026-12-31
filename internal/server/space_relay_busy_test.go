//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// #816: a machine whose own places on the relay are taken can't accept. It
// says so at once, before the relay's offer runs out, and the dialer gets
// through soon after a place is free.
func TestAMachineWithoutAPlaceDeclinesAtOnce(t *testing.T) {
	relay := newSpaceRelayFixture(t)
	nodes := newRelayedSpace(t, relay, 2)
	dialer, busy := nodes[0], nodes[1]
	awaitLive(t, dialer, busy)

	relay.takeNoAccepts()
	awaitRefusal(t, dialer, busy, protocol.RelayMachineBusy)

	relay.takeAccepts()
	awaitLive(t, dialer, busy)
}

// awaitLive waits for a live link whose first round n has recorded: one that
// drops earlier isn't redialed soon.
func awaitLive(t *testing.T, n, other autoNode) {
	t.Helper()
	live := func() bool { return bothEndsLive(n, []autoNode{other}) == 1 && syncOf(t, n, other).LastFailure == "" }
	for until := time.Now().Add(15 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		if live() && syncOf(t, n, other).LastSuccess != nil {
			return
		}
	}
	t.Fatalf("no live link within 15 s, last %+v", syncOf(t, n, other))
}

func syncOf(t *testing.T, n, other autoNode) protocol.ContactSyncView {
	t.Helper()
	if c := topologyContact(t, n, other); c.Summary != nil {
		return c.Summary.Sync
	}
	return protocol.ContactSyncView{}
}

// awaitRefusal waits until n knows why it doesn't reach other, for less time
// than the relay keeps an offer.
func awaitRefusal(t *testing.T, n, other autoNode, want string) {
	t.Helper()
	for until := time.Now().Add(4 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		if syncOf(t, n, other).RelayRefusal == want {
			return
		}
	}
	t.Fatalf("no %s within 4 s, last %+v", want, syncOf(t, n, other))
}

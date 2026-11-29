package hub

import (
	"context"
	"net"
	"testing"

	"github.com/pairtask/pairtask/internal/space"
)

// pausableHub is a hub that could dial: an identity and a dialer.
func pausableHub(t *testing.T) *Hub {
	t.Helper()
	h := newTestHub(t)
	if problem := h.loadIdentity(context.Background()); problem != "" {
		t.Fatal(problem)
	}
	h.pair.cfg.Dial = func(context.Context, string) (net.Conn, error) { return nil, net.ErrClosed }
	return h
}

func TestPausedHubReachesNobody(t *testing.T) {
	h := pausableHub(t)
	if !h.canDial() {
		t.Fatal("an unpaused hub with an identity and a dialer can't dial")
	}
	if !h.SetPaused(true) || h.SetPaused(true) {
		t.Fatal("SetPaused should report only a change")
	}
	reachesNobody(t, h)
}

// reachesNobody checks every way a paused hub could reach, or be reached.
func reachesNobody(t *testing.T, h *Hub) {
	t.Helper()
	if h.canDial() || !h.Paused() {
		t.Fatal("a paused hub can still dial")
	}
	if _, ok := h.claimLive("peer", false); ok {
		t.Fatal("a paused hub opened a dialing link")
	}
	if _, ok := h.claimLive("peer", true); ok {
		t.Fatal("a paused hub accepted a serving link")
	}
	if h.messagePins("peer") {
		t.Fatal("a paused hub admits message sessions")
	}
	if _, err := (spaceDialer{h: h}).ask(context.Background(), "relay:1", space.ConnectRequest{}); err != errPaused {
		t.Fatalf("a paused hub asked a space connection: %v", err)
	}
}

func TestPausingHaltsLiveLinksAndResumingKicksRelays(t *testing.T) {
	h := pausableHub(t)
	l, ok := h.claimLive("peer", false)
	if !ok {
		t.Fatal("no link claimed")
	}
	h.SetPaused(true)
	select {
	case <-l.stop:
	default:
		t.Fatal("pausing left a live link open")
	}
	h.SetPaused(false)
	select {
	case <-h.relayKick:
	default:
		t.Fatal("resuming didn't ask for a relay pass")
	}
	if !h.canDial() {
		t.Fatal("a resumed hub can't dial")
	}
}

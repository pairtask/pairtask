package hub

import "testing"

func TestSpaceOnlyPairingStopsRoundsOnAnAlreadyAdmittedLiveLink(t *testing.T) {
	f := newPausedSpaceFixture(t, addressPeer(t))
	admitted, err := f.hub.admit(f.ctx, f.target)
	messageWorkerOK(t, err)
	live, granted := f.hub.claimLive(f.target, false)
	if !granted {
		t.Fatal("fixture did not register a live link")
	}
	t.Cleanup(func() { f.hub.releaseLive(f.target, live) })
	link := f.hub.link(nil, live, FirstRound{Store: admitted})
	if !link.Confirmed() {
		t.Fatal("fixture did not admit a round on the current map")
	}

	f.loseOutageDirectory(t)
	select {
	case <-live.stop:
		return // the registered link was stopped when the map lapsed
	default:
	}
	if link.Confirmed() {
		t.Fatal("a live link admitted before the map lapsed can still start a round")
	}
}

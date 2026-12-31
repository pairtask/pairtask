package hub

import (
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// A hold may expire after the contact already used a different relay.
// Neither a late callback nor the old timer may free the other's place.
func TestLateCallbackAfterAnotherRelayAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &relayPlaces{}
		var wakes atomic.Int32
		p.freed = func() { wakes.Add(1) }
		p.hold(relayLeg{testRelay, "b"})(true)
		other := mustAccept(t, p, relayLeg{"second", "b"})
		wantOpen(t, p, 1, "after the callback used a different relay")
		time.Sleep(callbackHold)
		synctest.Wait()
		wantOpen(t, p, 0, "after expiry")
		late := mustAccept(t, p, relayLeg{testRelay, "b"})
		wantOpen(t, p, 1, "after a late callback")
		other()
		wantOpen(t, p, 1, "after the other relay closed")
		late()
		wantOpen(t, p, 0, "after both closed")
		if n := wakes.Load(); n != 3 {
			t.Fatalf("woken %d times, want one per release", n)
		}
	})
}

// The callback may fail while the code that knocked still hasn't heard
// the result. A new knock for this same contact can already have a hold.
func TestLateKnockResultLeavesNewHoldAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &relayPlaces{}
		old := p.hold(relayLeg{testRelay, "b"})
		refused := errors.New("accept refused")
		if conn, err := placed(nil, refused, mustAccept(t, p, relayLeg{testRelay, "b"})); conn != nil || err != refused {
			t.Fatal("accept error changed")
		}
		wantOpen(t, p, 0, "after the failed accept")
		next := p.hold(relayLeg{testRelay, "b"})
		old(false)
		wantOpen(t, p, 1, "after the old knock failed")
		next(true)
		call := mustAccept(t, p, relayLeg{testRelay, "b"})
		time.Sleep(2 * callbackHold)
		synctest.Wait()
		wantOpen(t, p, 1, "while the callback is still open")
		call()
		wantOpen(t, p, 0, "after the callback")
	})
}

func TestRacingClosesFreeOnePlace(t *testing.T) {
	p := &relayPlaces{}
	var wakes atomic.Int32
	p.freed = func() { wakes.Add(1) }
	a, b := net.Pipe()
	defer b.Close()
	conn, err := placed(a, nil, p.take(relayLeg{testRelay, ""}))
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() { <-start; _ = conn.Close() })
	}
	close(start)
	wg.Wait()
	wantOpen(t, p, 0, "after concurrent closes")
	if n := wakes.Load(); n != 1 {
		t.Fatalf("woken %d times for one close", n)
	}
}

// No connection closes while this contact is waiting. The start of
// the next minute must wake the worker without another post or a poll.
func TestAttemptWindowWakesWaitingWorkerOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &relayPlaces{}
		for range relayAttemptsMax {
			p.take(relayLeg{testRelay, ""})()
		}
		var wakes atomic.Int32
		p.freed = func() { wakes.Add(1) }
		for range 16 {
			if p.goes(testRelay, true, time.Now()) {
				t.Fatal("spent window allowed a call")
			}
		}
		time.Sleep(time.Minute - time.Millisecond)
		if wakes.Load() != 0 {
			t.Fatal("early wake")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if n := wakes.Load(); n != 1 {
			t.Fatalf("woken %d times for one window", n)
		}
		if !p.goes(testRelay, false, time.Now()) {
			t.Fatal("poll still blocked in new window")
		}
	})
}

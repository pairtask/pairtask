package hub

import (
	"strings"
	"testing"
	"time"
)

const testRelay = "00001111222233334444555566667777"

// filled is a relay with n places taken by others.
func filled(n int) *relayPlaces {
	p := &relayPlaces{}
	for range n {
		p.take(testRelay)
	}
	return p
}

func (p *relayPlaces) openNow() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.at(testRelay).open
}

func wantOpen(t *testing.T, p *relayPlaces, want int, when string) {
	t.Helper()
	if got := p.openNow(); got != want {
		t.Fatalf("%d places taken %s, want %d", got, when, want)
	}
}

func TestACallWaitsUntilAPlaceIsFree(t *testing.T) {
	p := filled(relayPlaceLimit - 1)
	woken := 0
	p.freed = func() { woken++ }
	free := p.take(testRelay)
	if p.room(testRelay, true, time.Now()) {
		t.Fatal("a call goes with every place taken")
	}
	free()
	free()
	wantOpen(t, p, relayPlaceLimit-1, "after a connection closed twice")
	if woken != 1 || !p.room(testRelay, true, time.Now()) {
		t.Fatalf("woken %d times, room %v", woken, p.room(testRelay, true, time.Now()))
	}
}

func TestAProbeGoesWhenNothingBecomesFree(t *testing.T) {
	p := filled(relayPlaceLimit)
	later := time.Now().Add(placeProbe)
	if p.room(testRelay, true, later.Add(-time.Second)) {
		t.Error("a probe went too early")
	}
	if !p.room(testRelay, true, later) {
		t.Error("no probe went")
	}
	if p.room(testRelay, true, later) {
		t.Error("two went at once")
	}
}

func TestAnotherRelayHasItsOwnPlaces(t *testing.T) {
	p := filled(relayPlaceLimit)
	if !p.room("another", true, time.Now()) || !p.scarce(time.Now()) {
		t.Error("the relays share their places")
	}
}

func TestTheCallAKnockAsksForGetsItsPlace(t *testing.T) {
	p := &relayPlaces{}
	settle := p.hold(testRelay, "b")
	settle(true)
	wantOpen(t, p, 1, "after the knock")
	stranger := p.accept(testRelay, "c")
	wantOpen(t, p, 2, "with a call from another contact")
	call := p.accept(testRelay, "b")
	wantOpen(t, p, 2, "with the call it asked for")
	stranger()
	call()
	wantOpen(t, p, 0, "at the end")
}

func TestAKnockInVainKeepsNoPlace(t *testing.T) {
	p := &relayPlaces{}
	p.hold(testRelay, "b")(false)
	wantOpen(t, p, 0, "after a knock that failed")
}

func TestACallThatNeverComesLosesItsPlace(t *testing.T) {
	p := &relayPlaces{}
	woken := make(chan struct{}, 1)
	p.freed = func() { woken <- struct{}{} }
	p.hold(testRelay, "b")(true)
	select {
	case <-woken:
	case <-time.After(5 * callbackHold):
		t.Fatal("the place is still held")
	}
	wantOpen(t, p, 0, "after the wait")
}

// The call may come before the knock has quite ended.
func TestACallDuringTheKnockTakesTheHoldOnce(t *testing.T) {
	p := &relayPlaces{}
	settle := p.hold(testRelay, "b")
	call := p.accept(testRelay, "b")
	settle(true)
	wantOpen(t, p, 1, "during the call")
	call()
	wantOpen(t, p, 0, "after the call")
}

func TestASessionThatMayNotStartLetsOthersGoFirst(t *testing.T) {
	r := newPoolRun()
	defer func() { close(r.end); r.pool.wg.Wait() }()
	blocked := true
	r.pool.may = func(j syncJob) bool { return j.key != "a" || !blocked }
	r.pool.ask(r.job("a"))
	r.pool.add(r.job("b"))
	r.pool.fill()
	if got := <-r.started; got != "b" {
		t.Fatalf("%s started first", got)
	}
	select {
	case got := <-r.started:
		t.Fatalf("%s started too", got)
	case <-time.After(20 * time.Millisecond):
	}
	blocked = false
	r.pool.fill()
	if got := <-r.started; got != "a" {
		t.Fatalf("%s followed", got)
	}
}

func TestTheLastAttemptsOfAMinuteAreForMessages(t *testing.T) {
	p := &relayPlaces{}
	call := func(n int) {
		for range n {
			p.take(testRelay)()
		}
	}
	now := time.Now()
	call(relayAttemptsScarce)
	if p.room(testRelay, false, now) || !p.room(testRelay, true, now) {
		t.Error("a call without a message goes, or one with a message doesn't")
	}
	call(relayAttemptsSpent - relayAttemptsScarce)
	if p.room(testRelay, true, now) {
		t.Error("nothing is left for calls that come in")
	}
	if !p.room(testRelay, false, now.Add(time.Minute+time.Second)) {
		t.Error("the next minute counts the last one's attempts")
	}
}

func TestSessionsWithAMessageGoFirst(t *testing.T) {
	r := newPoolRun()
	defer func() { close(r.end); r.pool.wg.Wait() }()
	r.pool.first = func(j syncJob) bool { return j.key == "e" }
	for _, key := range []string{"a", "b", "c", "d"} {
		r.pool.ask(r.job(key))
	}
	r.pool.add(r.job("e"))
	r.pool.fill()
	messageSyncEqual(t, strings.Join(r.take(t, messageSyncs), ""), "abce")
}

func TestAHeldPlaceIsNoAttempt(t *testing.T) {
	p := &relayPlaces{}
	tries := func() int { return p.at(testRelay).tries.n }
	p.hold(testRelay, "b")(true)
	messageSyncEqual(t, tries(), 0)
	p.accept(testRelay, "b")()
	messageSyncEqual(t, tries(), 1)
	p.accept(testRelay, "c")()
	messageSyncEqual(t, tries(), 2)
}

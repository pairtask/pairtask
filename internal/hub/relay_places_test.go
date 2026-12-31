package hub

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/space"
)

const testRelay = "00001111222233334444555566667777"

// filled is a relay with n places taken by others.
func filled(n int) *relayPlaces {
	p := &relayPlaces{}
	for range n {
		p.take(relayLeg{testRelay, ""})
	}
	return p
}

// goes is room for a caller without the lock.
func (p *relayPlaces) goes(relay string, message bool, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.room(relay, message, now)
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
	free := p.take(relayLeg{testRelay, ""})
	if p.goes(testRelay, true, time.Now()) {
		t.Fatal("a call goes with every place taken")
	}
	free()
	free()
	wantOpen(t, p, relayPlaceLimit-1, "after a connection closed twice")
	if woken != 1 || !p.goes(testRelay, true, time.Now()) {
		t.Fatalf("woken %d times, room %v", woken, p.goes(testRelay, true, time.Now()))
	}
}

func TestAProbeGoesWhenNothingBecomesFree(t *testing.T) {
	p := filled(relayPlaceLimit)
	later := time.Now().Add(placeProbe)
	if p.goes(testRelay, true, later.Add(-time.Second)) {
		t.Error("a probe went too early")
	}
	if !p.goes(testRelay, true, later) {
		t.Error("no probe went")
	}
	if p.goes(testRelay, true, later) {
		t.Error("two went at once")
	}
}

func TestAnotherRelayHasItsOwnPlaces(t *testing.T) {
	p := filled(relayPlaceLimit)
	if !p.goes("another", true, time.Now()) || !p.scarce(time.Now()) {
		t.Error("the relays share their places")
	}
}

func TestTheCallAKnockAsksForGetsItsPlace(t *testing.T) {
	p := &relayPlaces{}
	settle := p.hold(relayLeg{testRelay, "b"})
	settle(true)
	wantOpen(t, p, 1, "after the knock")
	stranger := mustAccept(t, p, relayLeg{testRelay, "c"})
	wantOpen(t, p, 2, "with a call from another contact")
	call := mustAccept(t, p, relayLeg{testRelay, "b"})
	wantOpen(t, p, 2, "with the call it asked for")
	stranger()
	call()
	wantOpen(t, p, 0, "at the end")
}

func TestAKnockInVainKeepsNoPlace(t *testing.T) {
	p := &relayPlaces{}
	p.hold(relayLeg{testRelay, "b"})(false)
	wantOpen(t, p, 0, "after a knock that failed")
}

func TestACallThatNeverComesLosesItsPlace(t *testing.T) {
	p := &relayPlaces{}
	woken := make(chan struct{}, 1)
	p.freed = func() { woken <- struct{}{} }
	p.hold(relayLeg{testRelay, "b"})(true)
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
	settle := p.hold(relayLeg{testRelay, "b"})
	call := mustAccept(t, p, relayLeg{testRelay, "b"})
	settle(true)
	wantOpen(t, p, 1, "during the call")
	call()
	wantOpen(t, p, 0, "after the call")
}

func TestASessionThatMayNotStartLetsOthersGoFirst(t *testing.T) {
	r := newPoolRun()
	defer func() { close(r.end); r.pool.wg.Wait() }()
	blocked := true
	r.pool.pass = func() func(syncJob) bool { return func(j syncJob) bool { return j.key != "a" || !blocked } }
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
			p.take(relayLeg{testRelay, ""})()
		}
	}
	now := time.Now()
	call(relayAttemptsScarce)
	if p.goes(testRelay, false, now) || !p.goes(testRelay, true, now) {
		t.Error("a call without a message goes, or one with a message doesn't")
	}
	call(relayAttemptsMax - relayAttemptsScarce - attemptsPerMessage)
	if !p.goes(testRelay, true, now) {
		t.Error("the last two attempts are a knock and its call")
	}
	call(1)
	if p.goes(testRelay, true, now) {
		t.Error("a knock goes with no attempt left for its call")
	}
	if !p.goes(testRelay, false, now.Add(time.Minute+time.Second)) {
		t.Error("the next minute counts the last one's attempts")
	}
}

func TestDirectMessagesGoBeforeRoomPosts(t *testing.T) {
	r := newPoolRun()
	defer func() { close(r.end); r.pool.wg.Wait() }()
	ranks := map[string]int{"d": rankRoom, "e": rankRoom, "f": rankRoom, "g": rankDirect}
	r.pool.rank = func(j syncJob) int { return ranks[j.key] }
	for _, key := range []string{"a", "b", "c", "d", "e", "f"} {
		r.pool.ask(r.job(key))
	}
	r.pool.add(r.job("g"))
	r.pool.fill()
	messageSyncEqual(t, strings.Join(r.take(t, messageSyncs), ""), "defg")
	r.endOne(t)
	messageSyncEqual(t, r.take(t, 1)[0], "a")
}

func TestAHeldPlaceIsNoAttempt(t *testing.T) {
	p := &relayPlaces{}
	tries := func() int { return p.at(testRelay).tries.n }
	p.hold(relayLeg{testRelay, "b"})(true)
	messageSyncEqual(t, tries(), 0)
	mustAccept(t, p, relayLeg{testRelay, "b"})()
	messageSyncEqual(t, tries(), 1)
	mustAccept(t, p, relayLeg{testRelay, "c"})()
	messageSyncEqual(t, tries(), 2)
}

// waitsFor is how long p lets a call to contact wait at now; 0 for as long
// as it likes.
func waitsFor(t *testing.T, p *relayPlaces, contact string, now time.Time) time.Duration {
	t.Helper()
	ctx, cancel := p.patience(context.Background(), contact, now)
	defer cancel()
	deadline, ok := ctx.Deadline()
	if !ok {
		return 0
	}
	return time.Until(deadline).Round(time.Second)
}

func TestACallWaitsShorterWhileOthersAreInLine(t *testing.T) {
	p, now := &relayPlaces{}, time.Now()
	messageSyncEqual(t, waitsFor(t, p, "b", now), 0)
	p.line.Store(1)
	messageSyncEqual(t, waitsFor(t, p, "b", now), shortAccept)
	messageSyncEqual(t, waitsFor(t, p, "b", now.Add(time.Minute)), 0) // a slow machine gets its time
	messageSyncEqual(t, waitsFor(t, p, "c", now), shortAccept)
	p.answered("b")
	messageSyncEqual(t, waitsFor(t, p, "b", now), shortAccept)
	messageSyncEqual(t, waitsFor(t, p, "c", now.Add(fullAcceptAfter)), shortAccept)
}

func TestACallThatGaveWayIsTriedAgainSoon(t *testing.T) {
	for err, want := range map[error]bool{
		errUnreachable{errGaveWay}:             true,
		errUnreachable{space.ErrRelayDeclined}: true,
		errUnreachable{space.ErrRelayNoAccept}: false,
		errUnreachable{space.ErrRelayOffline}:  false,
	} {
		if triesSoon(err) != want {
			t.Errorf("%v: tried again soon is %v", err, !want)
		}
	}
	if o := failedWith(dialToken{}, errUnreachable{errGaveWay}); o.failure != SyncUnreachable || o.relay != "" {
		t.Errorf("outcome %+v", o)
	}
}

func TestTheWorkerSaysHowManyStayInLine(t *testing.T) {
	r := newPoolRun()
	defer func() { close(r.end); r.pool.wg.Wait() }()
	var left []int
	r.pool.left = func(asked, _ int) { left = append(left, asked) }
	for _, key := range []string{"a", "b", "c", "d", "e", "f"} {
		r.pool.ask(r.job(key))
	}
	r.pool.fill()
	r.take(t, messageSyncs)
	if want := []int{5, 4, 3, 2}; !slices.Equal(left, want) {
		t.Errorf("said %v, want %v", left, want)
	}
}

func TestAPlaceIsGrantedToOneSession(t *testing.T) {
	p, now := filled(relayPlaceLimit-1), time.Now()
	if !p.grant(relayLeg{testRelay, "b"}, true, now) || p.grant(relayLeg{testRelay, "c"}, true, now) {
		t.Fatal("one free place, and not exactly one session may start")
	}
	free := p.take(relayLeg{testRelay, "b"})
	wantOpen(t, p, relayPlaceLimit, "during the call")
	p.ended("b")
	wantOpen(t, p, relayPlaceLimit, "while its link stays")
	free()
	wantOpen(t, p, relayPlaceLimit-1, "after it")
}

func TestASessionThatNeverCallsGivesItsPlaceBack(t *testing.T) {
	p := filled(relayPlaceLimit - 1)
	p.grant(relayLeg{testRelay, "b"}, true, time.Now())
	p.ended("b")
	wantOpen(t, p, relayPlaceLimit-1, "after the session")
	messageSyncEqual(t, p.at(testRelay).tries.n, relayPlaceLimit-1)
}

func TestACallThatFindsNoPlaceIsDeclined(t *testing.T) {
	p, now := filled(relayPlaceLimit-1), time.Now()
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "b"}, now), true)
	p.hold(relayLeg{testRelay, "b"})(true)
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "b"}, now), true) // its place is held
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "c"}, now), false)
}

func TestACallAfterTheLastAttemptIsDeclined(t *testing.T) {
	p, now := &relayPlaces{}, time.Now()
	for range relayAttemptsMax {
		p.take(relayLeg{testRelay, ""})()
	}
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "b"}, now), false)
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "b"}, now.Add(time.Minute+time.Second)), true)
}

// A place may become free while the worker walks along the line. It goes
// to nobody behind one that was just turned away.
func TestAPlaceFreedDuringTheWalkGoesToTheFront(t *testing.T) {
	f, now := newAddressFixture(t), time.Now()
	p := &f.h.places
	for range relayPlaceLimit - 1 {
		p.take(relayLeg{testRelay, ""})
	}
	free := p.take(relayLeg{testRelay, ""})
	pass := f.h.newCallPass(f.ctx)
	messageSyncEqual(t, pass.mayThrough(relayLeg{testRelay, "front"}, true, now), false)
	free()
	messageSyncEqual(t, pass.mayThrough(relayLeg{testRelay, "behind"}, true, now), false)
	messageSyncEqual(t, pass.mayThrough(relayLeg{"another", "behind"}, true, now), true)
	messageSyncEqual(t, f.h.newCallPass(f.ctx).mayThrough(relayLeg{testRelay, "front"}, true, now), true)
}

// Turning away a call without a message for want of attempts says nothing
// about those with one.
func TestACallWithAMessagePassesOneWithout(t *testing.T) {
	f, now := newAddressFixture(t), time.Now()
	for range relayAttemptsScarce {
		f.h.places.take(relayLeg{testRelay, ""})()
	}
	pass := f.h.newCallPass(f.ctx)
	messageSyncEqual(t, pass.mayThrough(relayLeg{testRelay, "poll"}, false, now), false)
	messageSyncEqual(t, pass.mayThrough(relayLeg{testRelay, "message"}, true, now), true)
}

// Receipts called in by machines that have the post must not use up the
// attempts for those that still wait for it.
func TestCallsNobodyAskedForLeaveAttemptsForMessages(t *testing.T) {
	p, now := &relayPlaces{}, time.Now()
	for range relayAttemptsMax - 5 {
		p.take(relayLeg{testRelay, ""})()
	}
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "receipt"}, now), true)
	p.unsent.Store(2)
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "receipt"}, now), true)
	settle := p.hold(relayLeg{testRelay, "asked"})
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "receipt"}, now), false)
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "asked"}, now), true)
	settle(false)
	p.unsent.Store(0)
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "receipt"}, now), true)
}

func TestTheWorkerSaysHowManyWaitForAMessage(t *testing.T) {
	r := newPoolRun()
	defer func() { close(r.end); r.pool.wg.Wait() }()
	r.pool.rank = func(j syncJob) int { return map[string]int{"b": rankRoom, "e": rankDirect, "f": rankRoom}[j.key] }
	r.pool.pass = func() func(syncJob) bool { return func(j syncJob) bool { return j.key != "f" } }
	var left []int
	r.pool.left = func(_, ranked int) { left = append(left, ranked) }
	for _, key := range []string{"a", "b", "e", "f"} {
		r.pool.ask(r.job(key))
	}
	r.pool.fill()
	r.take(t, 3)
	if want := []int{2, 1, 1, 1}; !slices.Equal(left, want) {
		t.Errorf("said %v, want %v", left, want)
	}
}

func mustAccept(t *testing.T, p *relayPlaces, l relayLeg) (free func()) {
	t.Helper()
	free, ok := p.accept(l, time.Now())
	if !ok {
		t.Fatalf("no place for the call of %s", l.contact)
	}
	return free
}

func TestCallsAtOnceDoNotShareTheLastPlace(t *testing.T) {
	p, now := &relayPlaces{}, time.Now()
	for range relayPlaceLimit - 1 {
		p.take(relayLeg{testRelay, ""})
	}
	var accepted atomic.Int32
	var calls sync.WaitGroup
	for range 50 {
		calls.Go(func() {
			if _, ok := p.accept(relayLeg{testRelay, "receipt"}, now); ok {
				accepted.Add(1)
			}
		})
	}
	calls.Wait()
	messageSyncEqual(t, accepted.Load(), 1)
	messageSyncEqual(t, p.at(testRelay).tries.n, relayPlaceLimit) // a call without a place cost no attempt
}

// A session that got its place but hasn't called yet may need two attempts.
func TestAGrantedKnockKeepsTheAttemptOfItsCall(t *testing.T) {
	p, now := &relayPlaces{}, time.Now()
	for range relayAttemptsMax - attemptsPerMessage {
		p.take(relayLeg{testRelay, ""})()
	}
	messageSyncEqual(t, p.grant(relayLeg{testRelay, "message"}, true, now), true)
	messageSyncEqual(t, p.admits(relayLeg{testRelay, "receipt"}, now), false)
	p.hold(relayLeg{testRelay, "message"})
	messageSyncEqual(t, p.at(testRelay).spoken(now), relayAttemptsMax)
	p.take(relayLeg{testRelay, "message"})
	messageSyncEqual(t, p.at(testRelay).spoken(now), relayAttemptsMax)
	mustAccept(t, p, relayLeg{testRelay, "message"})
}

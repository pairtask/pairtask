package hub

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/store"
)

// One contact this side dials comes after several it doesn't dial, in the
// order the store lists them. Each tick finds all of them due.
func TestContactsThisSideDoesNotDialKeepNoOneWaiting(t *testing.T) {
	f := newAddressFixture(t)
	var keys []string
	for i := range 3 * messageSyncs {
		keys = append(keys, messageWorkerContact(t, f.h, i+1))
	}
	slices.Sort(keys)
	last := keys[len(keys)-1]
	db, err := sql.Open("sqlite", strings.TrimSuffix(f.h.store.PeerDir(), ".peer"))
	messageWorkerOK(t, err)
	defer db.Close()
	_, err = db.Exec(`UPDATE peer_contacts SET destination='' WHERE identity_key<>?`, last)
	messageWorkerOK(t, err)
	tick, dialed := make(chan time.Time), make(chan string, 1)
	f.h.SetPairing(PairingConfig{Clock: time.Now, MessageTick: tick, Dial: func(_ context.Context, d string) (net.Conn, error) {
		select {
		case dialed <- d:
		default:
		}
		return nil, context.DeadlineExceeded
	}})
	go f.h.Run(f.ctx)
	t.Cleanup(func() { f.cancel(); addressAwait(t, f.h.Done()) })
	f.h.startMessageWorker(f.ctx)
	deadline := time.After(20 * time.Second)
	for passes := 0; ; {
		select {
		case <-dialed:
			return
		case tick <- time.Now():
			passes++
			time.Sleep(50 * time.Millisecond)
		case <-deadline:
			t.Fatalf("%d passes, and the one contact this side dials never had its turn", passes)
		}
	}
}

// poolRun is a pool whose sessions say when they start and wait to be ended.
type poolRun struct {
	pool    *syncPool
	started chan string
	end     chan struct{}
}

func newPoolRun() *poolRun {
	return &poolRun{pool: newSyncPool(), started: make(chan string, 64), end: make(chan struct{})}
}

func (r *poolRun) job(key string) syncJob {
	return syncJob{key: key, run: func() { r.started <- key; <-r.end }}
}

// take is the keys of the next n sessions to start, sorted.
func (r *poolRun) take(t *testing.T, n int) []string {
	t.Helper()
	var keys []string
	for range n {
		keys = append(keys, addressAwait(t, r.started))
	}
	slices.Sort(keys)
	return keys
}

// endOne ends a session and fills its slot, as the worker's loop does.
func (r *poolRun) endOne(t *testing.T) {
	t.Helper()
	r.end <- struct{}{}
	addressAwait(t, r.pool.freed)
	r.pool.fill()
}

func TestSessionsWaitInLineAndAskedOnesGoFirst(t *testing.T) {
	r := newPoolRun()
	defer func() { close(r.end); r.pool.wg.Wait() }()
	for _, key := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		r.pool.add(r.job(key))
	}
	r.pool.fill()
	messageSyncEqual(t, strings.Join(r.take(t, messageSyncs), ""), "abcd")
	r.pool.add(r.job("e")) // it waits already
	r.pool.ask(r.job("g")) // somebody has something for g now
	r.pool.ask(r.job("g"))
	r.pool.add(r.job("g"))
	r.pool.fill()
	messageSyncEqual(t, len(r.started), 0)
	for _, want := range []string{"g", "e", "f"} {
		r.endOne(t)
		messageSyncEqual(t, r.take(t, 1)[0], want)
	}
	messageSyncEqual(t, len(r.pool.asked)+len(r.pool.due), 0)
	messageSyncEqual(t, len(r.pool.slots), messageSyncs)
}

// stillDials are dials that hold their slot until released, each told by
// its destination, and then fail.
type stillDials struct{ started, end chan string }

func (d stillDials) dial(_ context.Context, destination string) (net.Conn, error) {
	d.started <- destination
	<-d.end
	return nil, context.DeadlineExceeded
}

// workerWith is a running worker over n contacts this side dials, with the
// first sessions holding every slot; the rest wait in line.
func workerWith(t *testing.T, n int) (*addressFixture, stillDials, chan time.Time) {
	t.Helper()
	f := newAddressFixture(t)
	for i := range n {
		messageWorkerContact(t, f.h, i+1)
	}
	d, tick := stillDials{make(chan string, 64), make(chan string)}, make(chan time.Time)
	f.h.SetPairing(PairingConfig{Clock: time.Now, MessageTick: tick, Dial: d.dial})
	go f.h.Run(f.ctx)
	t.Cleanup(func() { f.cancel(); close(d.end); addressAwait(t, f.h.Done()) })
	f.h.startMessageWorker(f.ctx)
	return f, d, tick
}

// takes is the destinations of the next n dials.
func (d stillDials) takes(t *testing.T, n int) []string {
	t.Helper()
	var out []string
	for range n {
		out = append(out, addressAwait(t, d.started))
	}
	return out
}

func TestAContactIsNotDialedAgainForAPassItsSessionSettled(t *testing.T) {
	const contacts = messageSyncs + 2
	_, d, tick := workerWith(t, contacts)
	seen := d.takes(t, messageSyncs)
	for range 3 {
		tick <- time.Now() // the running contacts are due by the schedule still
	}
	for range contacts - messageSyncs {
		d.end <- ""
		seen = append(seen, d.takes(t, 1)...)
	}
	for range messageSyncs {
		d.end <- "" // each fails, so its next time is a minute away
	}
	select {
	case again := <-d.started:
		t.Fatalf("%s was dialed again, after %v", again, seen)
	case <-time.After(200 * time.Millisecond):
	}
	slices.Sort(seen)
	messageSyncEqual(t, len(slices.Compact(seen)), contacts)
}

func TestNoRequestForASessionIsLost(t *testing.T) {
	const contacts = messageSyncs + 80
	f, d, _ := workerWith(t, contacts)
	d.takes(t, messageSyncs)
	last := fmt.Sprintf("sha256:%064x", contacts)
	for range 100 {
		f.h.SyncMessages(fmt.Sprintf("sha256:%064x", contacts-1))
	}
	f.h.SyncMessages(last)
	d.end <- ""
	d.takes(t, 1)
	d.end <- ""
	messageSyncEqual(t, d.takes(t, 1)[0], fmt.Sprintf("peer-%d:443", contacts))
}

func TestARequestPostedByThenGoesBeforeADueSession(t *testing.T) {
	r := newPoolRun()
	defer func() { close(r.end); r.pool.wg.Wait() }()
	posted := []syncJob{r.job("z")}
	r.pool.posted = func() []syncJob { p := posted; posted = nil; return p }
	for _, key := range []string{"a", "b", "c", "d"} {
		r.pool.add(r.job(key))
	}
	r.pool.fill()
	messageSyncEqual(t, strings.Join(r.take(t, messageSyncs), ""), "abcz")
	posted = []syncJob{r.job("y")}
	r.endOne(t)
	messageSyncEqual(t, r.take(t, 1)[0], "y")
}

// A notice that finds its contact busy is asked for again once the session
// ends (#799), and only then.
func TestANoticeGoesOutWhenTheRunningSessionEnds(t *testing.T) {
	h := newTestHub(t)
	due := func() bool {
		select {
		case <-h.msgs.notices:
			return true
		default:
			return false
		}
	}
	end, _ := h.claimContact("peer")
	due() // whatever start-up asked for
	if _, free := h.claimForNotice(store.NoticeDue{Contact: "peer"}); free {
		t.Fatal("a busy contact took a notice")
	}
	messageSyncEqual(t, due(), false)
	end(false)
	messageSyncEqual(t, due(), true)
	end, free := h.claimForNotice(store.NoticeDue{Contact: "peer"})
	messageSyncEqual(t, free, true)
	end(false)
	messageSyncEqual(t, due(), false) // it had its turn
}

// Of two control calls that cross, the one from the lower key counts: the
// higher key drops its own, whose place in the bound of one a minute goes to
// the session it yielded to, once.
func TestOfTwoCrossingControlCallsTheLowerKeysCounts(t *testing.T) {
	h := newAddressFixture(t).h
	now := time.Now()
	h.SetPairing(PairingConfig{Clock: func() time.Time { return now }})
	for contact, yields := range map[string]bool{"sha256:" + strings.Repeat("0", 64): true, "sha256:" + strings.Repeat("f", 64): false} {
		end, _ := h.claimContact(contact)
		messageSyncEqual(t, h.takeControl(contact), true)
		call, ctx := h.startCall(context.Background(), contact)
		if _, free := h.beginControl(contact); free {
			t.Fatal("two control sessions at once")
		}
		messageSyncEqual(t, ctx.Err() != nil, yields)
		messageSyncEqual(t, h.endCall(contact, call), yields)
		end(false)
		messageSyncEqual(t, h.takeControl(contact), false) // this side's own next call waits
		messageSyncEqual(t, h.takeHanded(contact), yields)
		messageSyncEqual(t, h.takeHanded(contact), false)
	}
}

func TestADroppedCallsPlaceLapsesWithItsMinute(t *testing.T) {
	h := newAddressFixture(t).h
	now := time.Now()
	h.SetPairing(PairingConfig{Clock: func() time.Time { return now }})
	contact := "sha256:" + strings.Repeat("0", 64)
	handOver := func() {
		messageSyncEqual(t, h.takeControl(contact), true)
		call, _ := h.startCall(context.Background(), contact)
		h.yieldCall(contact)
		h.endCall(contact, call)
		now = now.Add(messageBackoffMin)
	}
	handOver()
	messageSyncEqual(t, h.takeHanded(contact), false)
	handOver()
	messageSyncEqual(t, h.takeControl(contact), true) // the next minute begins with a call of its own
	messageSyncEqual(t, h.takeHanded(contact), false)
}

// lookups is a hub whose pauses end when the test says so.
type lookups struct {
	h     *Hub
	waits []time.Duration
	due   func()
}

func newLookups(t *testing.T) *lookups {
	l := &lookups{h: newAddressFixture(t).h}
	l.h.SetSpaceTiming(SpaceTiming{Now: time.Now, After: func(d time.Duration, f func()) func() bool {
		l.waits, l.due = append(l.waits, d), f
		return func() bool { return true }
	}})
	return l
}

func (l *lookups) asked() string { return fmt.Sprint(l.h.msgs.requests.takeNotices()) }

var errNoAnswer = errors.New("the space couldn't say")

func TestAFailedRouteLookupIsRepeatedAFewTimes(t *testing.T) {
	l := newLookups(t)
	n := store.NoticeDue{Contact: "peer", Gen: 1}
	for range lookupWaits {
		running := l.h.beginLookup(n)
		messageSyncEqual(t, l.h.beginLookup(n) == nil, true) // no second one beside it
		messageSyncEqual(t, l.h.endLookup("peer", running, errNoAnswer), true)
		messageSyncEqual(t, l.h.beginLookup(n) == nil, true) // nor during the pause
		messageSyncEqual(t, l.h.beginLookup(store.NoticeDue{Contact: "other", Gen: 1}) == nil, len(l.waits) > 1)
		l.due()
		messageSyncEqual(t, l.asked(), "[peer]")
	}
	messageSyncEqual(t, fmt.Sprint(l.waits), fmt.Sprint(lookupWaits))
	l.h.endLookup("peer", l.h.beginLookup(n), errNoAnswer)
	messageSyncEqual(t, len(l.waits), len(lookupWaits)) // left to the ticks
	l.h.endLookup("peer", l.h.beginLookup(n), nil)
	l.h.endLookup("peer", l.h.beginLookup(n), errNoAnswer)
	messageSyncEqual(t, l.waits[len(l.waits)-1], lookupWaits[0]) // an answer in between starts over
}

func TestAnOutdatedLookupChangesNothingForTheNewerNotice(t *testing.T) {
	l := newLookups(t)
	old := l.h.beginLookup(store.NoticeDue{Contact: "peer", Gen: 1})
	newer := l.h.beginLookup(store.NoticeDue{Contact: "peer", Gen: 2})
	messageSyncEqual(t, newer != nil, true)                                                     // it doesn't wait for the old one
	messageSyncEqual(t, l.h.beginLookup(store.NoticeDue{Contact: "peer", Gen: 1}) == nil, true) // nor gives way to it
	messageSyncEqual(t, l.h.endLookup("peer", old, errNoAnswer), false)
	messageSyncEqual(t, len(l.waits), 0)
	messageSyncEqual(t, l.h.endLookup("peer", newer, errNoAnswer), true)
	messageSyncEqual(t, fmt.Sprint(l.waits), fmt.Sprint(lookupWaits[:1]))
	pause := l.due
	latest := l.h.beginLookup(store.NoticeDue{Contact: "peer", Gen: 3})
	pause() // of the notice before
	messageSyncEqual(t, l.asked(), "[]")
	messageSyncEqual(t, latest.taken, true)
}

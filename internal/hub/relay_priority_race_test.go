package hub

import (
	"testing"
	"time"
)

// A place opens after the worker tried the direct message but before it
// reached the room copy. The room copy must not take that place first.
// Jobs for another relay may still start in this pass.
func TestRelayFreedMidScanKeepsDirectMessageFirst(t *testing.T) {
	h := new(Hub)
	p := &h.places
	for range relayPlaceLimit - 1 {
		p.take(relayLeg{testRelay, ""})
	}
	free := p.take(relayLeg{testRelay, "busy"})
	pool := newSyncPool()
	ranks := map[string]int{"room": rankRoom, "urgent": rankRoom}
	pool.rank = func(j syncJob) int { return ranks[j.contact] }
	freed := freeAfter(t, "urgent", free)
	relays := map[string]string{"room": testRelay, "urgent": testRelay, "other": "second"}
	pool.pass = func() func(syncJob) bool {
		pass := h.newCallPass(t.Context())
		return func(j syncJob) bool {
			return freed(j, pass.mayThrough(relayLeg{relays[j.contact], j.contact}, true, time.Now()))
		}
	}
	for _, key := range []string{"room", "urgent", "other"} {
		pool.ask(syncJob{key: key, contact: key})
	}
	// The direct message arrived after both room copies were queued.
	ranks["urgent"] = rankDirect
	for turn, want := range []string{"other", "urgent", "room"} {
		job, ok := pool.next()
		if !ok || job.contact != want {
			t.Fatalf("turn %d chose %q, want %q", turn+1, job.contact, want)
		}
		p.ended(job.contact)
	}
}

// freeAfter calls free once, right after contact was turned away, and
// fails the test when that never happened.
func freeAfter(t *testing.T, contact string, free func()) func(j syncJob, ok bool) bool {
	released := false
	t.Cleanup(func() { messageSyncEqual(t, released, true) })
	return func(j syncJob, ok bool) bool {
		if released || ok {
			return ok
		}
		if j.contact == contact {
			released = true
			free()
		}
		return ok
	}
}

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
		p.take(testRelay, "")
	}
	free := p.take(testRelay, "busy")
	pool := newSyncPool()
	ranks := map[string]int{"room": rankRoom, "urgent": rankRoom}
	pool.rank = func(j syncJob) int { return ranks[j.contact] }
	released := false
	pool.pass = func() func(syncJob) bool {
		pass := h.newCallPass(t.Context())
		return func(j syncJob) bool {
			relay := testRelay
			if j.contact == "other" {
				relay = "second"
			}
			ok := pass.mayThrough(relay, j.contact, true, time.Now())
			if !ok && j.contact == "urgent" && !released {
				released = true
				free()
			}
			return ok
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
	if !released {
		t.Error("did not exercise a mid-scan close")
	}
}

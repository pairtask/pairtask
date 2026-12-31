package hub

import (
	"testing"
	"time"
)

// A poll can become unnecessary while it waits for another session.
// The worker has already granted a place when the due check runs.
func TestSettledPollReturnsItsRelayPlace(t *testing.T) {
	h := new(Hub)
	h.pair.cfg = defaultPairingConfig()
	h.msgs.init()
	const contact = "b"
	var wakes int
	h.places.freed = func() { wakes++ }
	job := h.dueSyncJob(t.Context(), contact)
	h.msgs.syncs[contact] = &MessageSync{NextAt: h.pair.cfg.Clock().Add(time.Hour)}
	pool := newSyncPool()
	may := func(j syncJob) bool {
		if !h.places.grant(relayLeg{testRelay, j.contact}, false, time.Now()) {
			t.Fatal("poll refused")
		}
		wantOpen(t, &h.places, 1, "before dispatch")
		return true
	}
	pool.pass = func() func(syncJob) bool { return may }
	pool.finish = h.places.ended
	pool.add(job)
	pool.fill()
	pool.wg.Wait()
	wantOpen(t, &h.places, 0, "after a poll found its round already settled")
	if wakes != 1 {
		t.Fatalf("woken %d times for one unused place", wakes)
	}
	h.places.mu.Lock()
	defer h.places.mu.Unlock()
	if n := h.places.at(testRelay).tries.n; n != 0 {
		t.Fatalf("unused place cost %d attempts", n)
	}
}

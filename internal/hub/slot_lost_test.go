package hub

import (
	"testing"
	"testing/synctest"
	"time"
)

// A slot that was open and closes is asked for again at once, not at the
// next pass; one that closed right after it opened is not.
func TestALostListenSlotIsAskedForAgain(t *testing.T) {
	for _, c := range []struct {
		name  string
		lived time.Duration
		asks  int
	}{
		{"steady", slotSteady, 1},
		{"closed at once", slotSteady - 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := &Hub{relayKick: make(chan struct{}, 1)}
				go h.slotLost(t.Context(), c.lived)
				time.Sleep(slotAgainAfter)
				synctest.Wait()
				messageSyncEqual(t, len(h.relayKick), c.asks)
			})
		})
	}
}

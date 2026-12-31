package hub

import "testing"

// The two offers are in the slot together. Neither worker has run yet.
// Only the first may use the last attempt or the place held by a knock.
func TestTwoOffersCannotShareOneHoldOrAttempt(t *testing.T) {
	for _, c := range []struct {
		name               string
		open, used, unsent int
		callback           bool
	}{
		{"last attempt", 0, relayAttemptsMax - 1, 0, false},
		{"a message still waits", 0, relayAttemptsMax - attemptsPerMessage - 1, 1, false},
		{"one hold for two callbacks", relayPlaceLimit - 1, relayPlaceLimit - 1, 0, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := relaySlots{h: &Hub{}}
			p := &s.h.places
			for range c.open {
				p.take(relayLeg{testRelay, ""})
			}
			for i := c.open; i < c.used; i++ {
				p.take(relayLeg{testRelay, ""})()
			}
			p.unsent.Store(int32(c.unsent))
			if c.callback {
				defer p.hold(relayLeg{testRelay, "a"})(false)
			}
			opening := make(chan struct{}, maxRelayAccepts)
			free, ok := s.admit(relayLeg{testRelay, "a"}, opening)
			messageSyncEqual(t, ok, true)
			_, ok = s.admit(relayLeg{testRelay, "a"}, opening)
			messageSyncEqual(t, ok, false)
			messageSyncEqual(t, len(opening), 1)
			wantOpen(t, p, c.open+1, "after both offers")
			messageSyncEqual(t, p.at(testRelay).tries.n, c.used+1)
			free()
			<-opening
			wantOpen(t, p, c.open, "after the call")
		})
	}
}

package hub

import (
	"github.com/pairtask/pairtask/internal/space"
	"testing"
)

// An asked dial can start once the earlier dial has released the
// contact. The earlier failure is still checking the outbox.
func TestEarlierBusyCannotShortenALaterRefusal(t *testing.T) {
	f := busyReading(t)
	h := f.h
	// A successful round clears the failure count but does not refund
	// this minute's quick retries.
	h.recordSync(f.key, "", true)
	c := f.contact(t)
	f.h.SyncMessages(f.key)
	f.run(t)
	token, current := h.markDialed(c)
	messageSyncEqual(t, current, true)
	older := failedWith(token, errUnreachable{space.ErrRelayDeclined})
	messageSyncEqual(t, h.recordDial(f.key, older), true)
	// The next requested connection hits the rate limit in the
	// same generation before the busy result adjusts its poll.
	newer, ok := h.markDialed(c)
	messageSyncEqual(t, ok, true)
	rate := failedWith(newer, errUnreachable{space.RelayRefusal{Reason: space.RelayTooManyAttempts}})
	h.syncFailed(f.ctx, c, rate, false)
	s := h.MessageSyncStatus(f.key)
	messageSyncEqual(t, s.Failures, 3)
	messageSyncEqual(t, s.RelayRefusal, space.RelayTooManyAttempts)
	h.door(f.key).pollEarlier(f.ctx, older)
	after := h.MessageSyncStatus(f.key)
	if after.NextAt != s.NextAt {
		t.Fatalf("earlier busy result cut the rate-limit pause from %v to %v", s.NextAt.Sub(f.now), after.NextAt.Sub(f.now))
	}
}

package chat_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Messages that wait to leave (#437): said once, with why, after two
// minutes; the tab keeps the dot until they leave.
func TestWaitingMessagesAreSaidOnceWithWhy(t *testing.T) {
	h, key := holdChat(t)
	failing := time.Now().Add(-time.Hour)
	waiting := func(since time.Time, queued int) protocol.PairingContactSummary {
		return protocol.PairingContactSummary{
			Sync:    protocol.ContactSyncView{Dials: true, LastFailure: "relay connection refused", Failures: 3, FailingSince: &failing},
			Waiting: &protocol.WaitingView{Queued: queued, Since: since},
		}
	}
	before := h.m.State().Status
	holdChanged(t, h, key, waiting(time.Now().Add(-time.Minute), 1))
	chatEqual(t, "a minute isn't said", h.m.State().Status, before)

	holdChanged(t, h, key, waiting(time.Now().Add(-5*time.Minute), 2))
	v3Contains(t, h.m.State().Status, "2 of your messages have waited to remote since")
	v3Contains(t, h.m.State().Status, "delivery unconfirmed: unreachable since")
	v3Contains(t, h.m.State().Status, "relay connection refused")
	v3Contains(t, holdTab(h, key), " •")

	told := h.m.State().Status
	holdChanged(t, h, key, waiting(time.Now().Add(-5*time.Minute).Truncate(time.Hour), 3))
	chatEqual(t, "a new oldest is a new wait", h.m.State().Status != told, true)
	told = h.m.State().Status
	holdChanged(t, h, key, waiting(time.Now().Add(-5*time.Minute).Truncate(time.Hour), 4))
	chatEqual(t, "the same wait is said once", h.m.State().Status, told)

	holdChanged(t, h, key, protocol.PairingContactSummary{})
	chatEqual(t, "no dot once they left", strings.Contains(holdTab(h, key), "•"), false)
}

// A hold that starts in the same read as a long wait is still said.
func TestWaitingKeepsAHoldSaidInTheSameRead(t *testing.T) {
	h, key := holdChat(t)
	failing := time.Now().Add(-time.Hour)
	holdChanged(t, h, key, protocol.PairingContactSummary{
		Sync:     protocol.ContactSyncView{Dials: true, LastFailure: "timeout", Failures: 2, FailingSince: &failing},
		HeldFrom: &protocol.HeldFromView{Since: holdStart, Refused: 1},
		Waiting:  &protocol.WaitingView{Queued: 1, Since: time.Now().Add(-10 * time.Minute)},
	})
	v3Contains(t, h.m.State().Status, "Inbox from remote is full")
	v3Contains(t, h.m.State().Status, "1 of your messages has waited to remote")
}

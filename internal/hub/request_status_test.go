package hub

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A reason for waiting is only ever something seen. An open link is none,
// and neither is a dial direction nobody has established yet.
func TestQueuedRequestNamesOnlyWhatWasSeen(t *testing.T) {
	at := time.Date(2026, 12, 27, 14, 23, 0, 0, time.UTC)
	held := &protocol.HeldView{Reason: protocol.HeldInboxFull, Queued: 3, Since: at}
	for name, c := range map[string]struct {
		summary protocol.PairingContactSummary
		says    string
	}{
		"never tried":                 {protocol.PairingContactSummary{}, ""},
		"open link they dialled":      {protocol.PairingContactSummary{Sync: protocol.ContactSyncView{Live: true}}, ""},
		"open link after a failure":   {protocol.PairingContactSummary{Sync: protocol.ContactSyncView{Live: true, FailingSince: &at, LastFailure: "timeout"}}, ""},
		"open link, their inbox full": {protocol.PairingContactSummary{Sync: protocol.ContactSyncView{Live: true}, Held: held}, "its inbox is full: 3 of these wait until it reads"},
		"failing":                     {protocol.PairingContactSummary{Sync: protocol.ContactSyncView{Dials: true, FailingSince: &at, LastFailure: "timeout"}}, "unreachable since 14:23 UTC: timeout"},
		"no session now":              {protocol.PairingContactSummary{Sync: protocol.ContactSyncView{LastSuccess: &at}}, "the last session with it was at 27 Dec 14:23 UTC"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := queuedWhy(c.summary); got != c.says {
				t.Fatalf("says %q, want %q", got, c.says)
			}
		})
	}
}

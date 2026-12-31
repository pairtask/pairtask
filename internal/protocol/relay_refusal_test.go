package protocol

import (
	"strings"
	"testing"
	"time"
)

func TestRelayWords(t *testing.T) {
	for refusal, want := range map[string]string{
		"": "", RelayFull: "the relay is full", RelaySpaceFull: "your space is at its connection limit",
		RelayWorkspaceFull: "this machine is at its connection limit", RelayTooManyAttempts: "trying again soon",
		RelayMachineBusy: "it is busy with other connections right now",
		RelayNoReason:    "can't connect through the relay right now", "from_the_future": "can't connect through the relay right now",
	} {
		if got := RelayWords(refusal); got != want {
			t.Errorf("%q reads %q, want %q", refusal, got, want)
		}
	}
}

// Nobody reads that a machine is unreachable because a relay has no room.
func TestWaitingForAFullRelay(t *testing.T) {
	since := time.Date(2026, 12, 30, 9, 5, 0, 0, time.UTC)
	c := PairingContactView{Summary: &PairingContactSummary{Sync: ContactSyncView{Dials: true, LastFailure: "unreachable", RelayRefusal: RelayFull, FailingSince: &since}}}
	if got := WaitingReason(c); got != "the relay is full" {
		t.Errorf("waits because %q", got)
	}
	c.Summary.Sync.RelayRefusal = ""
	if got := WaitingReason(c); !strings.HasPrefix(got, "unreachable since") {
		t.Errorf("waits because %q", got)
	}
}

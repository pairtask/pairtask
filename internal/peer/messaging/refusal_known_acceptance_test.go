package messaging_test

import (
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

func refusedFrame(t *testing.T, class, reason string) []byte {
	t.Helper()
	frame, err := messaging.EncodeRefused(messaging.Refused{ID: "m", Refusal: messaging.Refusal{Class: class, Reason: reason}})
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

// A room post from an agent that isn't a member is refused for good.
func TestNotMemberIsATerminalRefusal(t *testing.T) {
	assertRefusalClass(t, messaging.ReasonNotMember, messaging.Terminal, messaging.Transient)
}

// A v1777 peer refused not_member with no class. That refusal reads as
// the terminal one it is, so the message ends and the ones queued behind
// it go, instead of every sync stopping on it (work Mac, 2026-12-22).
func TestAClasslessRefusalForAKnownReasonTakesItsClass(t *testing.T) {
	r, err := messaging.DecodeRefused(refusedFrame(t, "", messaging.ReasonNotMember))
	if err != nil {
		t.Fatal(err)
	}
	if r.Class != messaging.Terminal || r.Reason != messaging.ReasonNotMember {
		t.Fatalf("got %+v", r.Refusal)
	}
}

// A terminal refusal for a reason this side doesn't know yet is still
// final: it ends that message as invalid rather than stopping the sync.
func TestATerminalRefusalForAnUnknownReasonEndsTheMessage(t *testing.T) {
	r, err := messaging.DecodeRefused(refusedFrame(t, messaging.Terminal, "from_a_newer_peer"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Class != messaging.Terminal || r.Reason != messaging.ReasonInvalid {
		t.Fatalf("got %+v", r.Refusal)
	}
}

// What can't be read as final never becomes final: a transient refusal
// for an unknown reason, or one with neither a class nor a known reason.
func TestAnUnknownTransientOrClasslessRefusalIsNeverMadeFinal(t *testing.T) {
	for _, c := range []struct{ class, reason string }{{messaging.Transient, "from_a_newer_peer"}, {"", "from_a_newer_peer"}, {messaging.Terminal, messaging.ReasonBusy}} {
		if r, err := messaging.DecodeRefused(refusedFrame(t, c.class, c.reason)); !errors.Is(err, messaging.ErrProtocol) {
			t.Errorf("%q/%q: got %+v, %v", c.class, c.reason, r.Refusal, err)
		}
	}
}

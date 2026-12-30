package protocol

import (
	"fmt"
	"time"
)

// WaitingReason is why a message to c may not have left, as this node knows
// it: its inbox is full, its sessions fail, it opens the connection and
// hasn't, or simply when the last session was.
func WaitingReason(c PairingContactView) string {
	s := c.Summary
	switch {
	case s == nil:
		return "its state isn't known here"
	case s.Held != nil:
		return fmt.Sprintf("its inbox is full: %d of these wait until it reads", s.Held.Queued)
	case s.Sync.FailingSince != nil && s.Sync.LastFailure != "":
		return failingReason(s.Sync, utcClock(*s.Sync.FailingSince))
	case !s.Sync.Dials:
		return "it opens the connection to this machine, and hasn't" + sinceSession(s.Sync)
	case s.Sync.LastSuccess != nil:
		return "no session" + sinceSession(s.Sync)
	}
	return "it hasn't been reached yet"
}

// failingReason is why sessions have failed since then. A relay without room
// says nothing against the other machine, and only the last attempt is known
// to have failed for it, so it gets no time.
func failingReason(s ContactSyncView, since string) string {
	if words := RelayWords(s.RelayRefusal); words != "" {
		return words
	}
	return "unreachable since " + since + ": " + s.LastFailure
}

func sinceSession(s ContactSyncView) string {
	if s.LastSuccess == nil {
		return " yet"
	}
	return " since " + utcClock(*s.LastSuccess)
}

func utcClock(t time.Time) string { return t.UTC().Format("15:04 UTC") }

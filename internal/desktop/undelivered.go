package desktop

import (
	"fmt"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A message to a paired workspace waits in this node's queue until a
// session takes it there (#437). While it waits nothing else says so, and
// "queued", "delivered" and "the other side can't be reached" look alike
// to whoever sent it. So once a message has waited undeliveredAfter, every
// tool result says so, with why as far as this node knows, once until it
// changes; wait_inbox returns for it too. Delivery stays unconfirmed: a
// later session may still refuse it.

// undeliveredAfter is how long a message waits before it is reported. A
// variable only so a test needn't wait it out.
var undeliveredAfter = 2 * time.Minute

// UndeliveredView is one paired workspace's messages from this node that
// still wait: how many, since when, and why as far as this node knows.
type UndeliveredView struct {
	Contact  string    `json:"contact"`
	Name     string    `json:"name"`
	Count    int       `json:"count"`
	OldestAt time.Time `json:"oldest_at"`
	Why      string    `json:"why"`
}

// undelivered is the contacts whose oldest waiting message is older than
// undeliveredAfter at now.
func undelivered(contacts []protocol.PairingContactView, now time.Time) []UndeliveredView {
	var out []UndeliveredView
	for _, c := range contacts {
		w := waitingOf(c)
		if w == nil || now.Sub(w.Since) < undeliveredAfter {
			continue
		}
		out = append(out, UndeliveredView{Contact: c.IdentityKey, Name: contactName(c), Count: w.Queued, OldestAt: w.Since, Why: protocol.WaitingReason(c)})
	}
	return out
}

// waitingOf is c's waiting messages, nil when none or it isn't paired now.
func waitingOf(c protocol.PairingContactView) *protocol.WaitingView {
	if c.Summary == nil || c.UnpairedAt != nil {
		return nil
	}
	return c.Summary.Waiting
}

// sendWaiting is what a send to c says when c is known to be unreachable
// now: the message is queued, and delivery isn't confirmed. "" otherwise.
func sendWaiting(c protocol.PairingContactView) string {
	if !knownUnreachable(c.Summary) {
		return ""
	}
	return "Queued; delivery isn't confirmed: " + contactName(c) + " " + protocol.WaitingReason(c) + ". check_inbox shows its state."
}

// knownUnreachable: no live link, and its inbox is full or its sessions
// fail now.
func knownUnreachable(s *protocol.PairingContactSummary) bool {
	if s == nil || s.Sync.Live {
		return false
	}
	return s.Held != nil || s.Sync.FailingSince != nil
}

// newlyUndelivered is what of found consumer wasn't told yet. A contact
// whose messages all left is cleared, so a later wait is said again.
func (n *Node) newlyUndelivered(consumer string, contacts []protocol.PairingContactView, found []UndeliveredView) []UndeliveredView {
	byContact := map[string]UndeliveredView{}
	for _, u := range found {
		byContact[u.Contact] = u
	}
	var out []UndeliveredView
	for _, c := range contacts {
		u, waits := byContact[c.IdentityKey]
		said := ""
		if waits {
			said = fmt.Sprintf("%d %s %s", u.Count, u.OldestAt.Format(time.RFC3339Nano), u.Why)
		}
		if n.told.changed(consumer, "undelivered\x00"+c.IdentityKey, said) != "" {
			out = append(out, u)
		}
	}
	return out
}
